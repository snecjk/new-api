package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type affiliateRateResponse struct {
	Success bool               `json:"success"`
	Data    map[string]float64 `json:"data"`
}

// setupAffiliateAPI 建立内存数据库并注册带登录校验的提成相关路由，返回请求辅助函数
func setupAffiliateAPI(t *testing.T) func(method, path, accessToken string) *httptest.ResponseRecorder {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
	})

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.AffCommissionRecord{}, &model.AffTransferRecord{}))
	model.DB, model.LOG_DB = db, db

	common.RedisEnabled = false
	oldPasswordLoginEnabled := common.PasswordLoginEnabled
	common.PasswordLoginEnabled = true
	t.Cleanup(func() {
		common.PasswordLoginEnabled = oldPasswordLoginEnabled
	})

	engine := gin.New()
	group := engine.Group("/api/user")
	group.Use(middleware.UserAuth())
	group.GET("/aff/commissions", GetAffCommissionRecords)
	group.GET("/aff/transfers", GetAffTransferRecords)
	group.GET("/aff/rate", GetAffCommissionRate)

	return func(method, path, accessToken string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, path, nil)
		if accessToken != "" {
			request.Header.Set("Authorization", "Bearer "+accessToken)
		}
		engine.ServeHTTP(recorder, request)
		return recorder
	}
}

func createAffiliateAPIUser(t *testing.T, id int, accessToken string) *model.User {
	t.Helper()
	user := &model.User{
		Id:          id,
		Username:    "affiliate_api_user_" + common.GetRandomString(8),
		Password:    "password-not-used",
		DisplayName: "affiliate",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		AffCode:     "affa" + common.GetRandomString(8),
		AccessToken: &accessToken,
	}
	require.NoError(t, model.DB.Create(user).Error)
	return user
}

func TestAffiliateEndpointsRejectUnauthenticatedRequests(t *testing.T) {
	request := setupAffiliateAPI(t)

	for _, path := range []string{"/api/user/aff/commissions", "/api/user/aff/transfers", "/api/user/aff/rate"} {
		response := request(http.MethodGet, path, "")
		assert.Equal(t, http.StatusUnauthorized, response.Code, path)
		assert.Contains(t, response.Body.String(), "AUTH_UNAUTHORIZED", path)
	}
}

func TestAffiliateEndpointsReturnOnlyOwnRecords(t *testing.T) {
	request := setupAffiliateAPI(t)
	previousRate := operation_setting.GetPaymentSetting().AffTopupCommissionRate
	t.Cleanup(func() {
		operation_setting.GetPaymentSetting().AffTopupCommissionRate = previousRate
	})
	operation_setting.GetPaymentSetting().AffTopupCommissionRate = 0.1

	alice := createAffiliateAPIUser(t, 8801, "alice-token")
	bob := createAffiliateAPIUser(t, 8802, "bob-token")
	require.NoError(t, model.DB.Create(&model.AffCommissionRecord{UserId: alice.Id, InviteeUserId: bob.Id, CreditedQuota: 10, CommissionQuota: 1, CreatedAt: 100}).Error)
	require.NoError(t, model.DB.Create(&model.AffCommissionRecord{UserId: bob.Id, InviteeUserId: alice.Id, CreditedQuota: 20, CommissionQuota: 2, CreatedAt: 100}).Error)
	require.NoError(t, model.DB.Create(&model.AffTransferRecord{UserId: alice.Id, TransferQuota: 1, CreatedAt: 100}).Error)

	commissions := request(http.MethodGet, "/api/user/aff/commissions", "alice-token")
	require.Equal(t, http.StatusOK, commissions.Code)
	var commissionPayload struct {
		Success bool `json:"success"`
		Data    struct {
			Items []struct {
				UserId        int    `json:"user_id"`
				InviteeUserId int    `json:"invitee_user_id"`
				InviteeName   string `json:"invitee_name"`
			} `json:"items"`
			Total int `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(commissions.Body.Bytes(), &commissionPayload))
	require.True(t, commissionPayload.Success)
	assert.Equal(t, 1, commissionPayload.Data.Total, "只返回当前登录用户的返佣记录")
	require.Len(t, commissionPayload.Data.Items, 1)
	assert.Equal(t, alice.Id, commissionPayload.Data.Items[0].UserId)
	assert.Equal(t, bob.Id, commissionPayload.Data.Items[0].InviteeUserId)
	assert.Equal(t, bob.Username, commissionPayload.Data.Items[0].InviteeName, "应填充被邀请人用户名")

	transfers := request(http.MethodGet, "/api/user/aff/transfers", "bob-token")
	require.Equal(t, http.StatusOK, transfers.Code)
	var transferPayload struct {
		Success bool `json:"success"`
		Data    struct {
			Items []struct {
				UserId int `json:"user_id"`
			} `json:"items"`
			Total int `json:"total"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(transfers.Body.Bytes(), &transferPayload))
	require.True(t, transferPayload.Success)
	assert.Equal(t, 0, transferPayload.Data.Total, "bob 没有转入记录，不应看到 alice 的记录")
	assert.Empty(t, transferPayload.Data.Items)

	rate := request(http.MethodGet, "/api/user/aff/rate", "alice-token")
	require.Equal(t, http.StatusOK, rate.Code)
	var ratePayload affiliateRateResponse
	require.NoError(t, common.Unmarshal(rate.Body.Bytes(), &ratePayload))
	require.True(t, ratePayload.Success)
	assert.InDelta(t, 0.1, ratePayload.Data["rate"], 1e-9)
}
