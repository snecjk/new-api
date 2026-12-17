package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupBatchBindSubscriptionTest(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	oldPayment := *operation_setting.GetPaymentSetting()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.SubscriptionPlan{}, &model.SubscriptionRPMTier{}, &model.UserSubscription{}, &model.User{}, &model.Log{}))
	model.DB, model.LOG_DB = db, db
	operation_setting.GetPaymentSetting().ComplianceConfirmed = true
	operation_setting.GetPaymentSetting().ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.RedisEnabled = oldRedis
		*operation_setting.GetPaymentSetting() = oldPayment
		conn, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, conn.Close())
	})
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/batch", func(c *gin.Context) { c.Set("id", 1); AdminBatchBindSubscription(c) })
	return router, db
}

func postBatchBind(t *testing.T, router *gin.Engine, body map[string]any) (bool, string) {
	t.Helper()
	data, err := common.Marshal(body)
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/batch", bytes.NewReader(data))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)
	var response struct {
		Success bool
		Message string
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	return response.Success, response.Message
}

func TestAdminBatchBindSubscriptionRejectsInvalidRequests(t *testing.T) {
	router, db := setupBatchBindSubscriptionTest(t)
	tooMany := make([]int, 101)
	for i := range tooMany {
		tooMany[i] = i + 1
	}
	cases := []struct {
		name string
		body map[string]any
	}{
		{name: "empty user ids", body: map[string]any{"user_ids": []int{}, "plan_id": 1}},
		{name: "more than 100 users", body: map[string]any{"user_ids": tooMany, "plan_id": 1}},
		{name: "non-positive user id", body: map[string]any{"user_ids": []int{1, 0}, "plan_id": 1}},
		{name: "invalid plan id", body: map[string]any{"user_ids": []int{1}, "plan_id": 0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			success, _ := postBatchBind(t, router, tc.body)
			assert.False(t, success)
			var count int64
			require.NoError(t, db.Model(&model.UserSubscription{}).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestAdminBatchBindSubscriptionDeduplicatesUserIds(t *testing.T) {
	router, db := setupBatchBindSubscriptionTest(t)
	plan := model.SubscriptionPlan{Id: 9401, Title: "Batch API", DurationUnit: model.SubscriptionDurationMonth, DurationValue: 1, TotalAmount: 100, Enabled: true}
	require.NoError(t, db.Create(&plan).Error)
	model.InvalidateSubscriptionPlanCache(plan.Id)
	require.NoError(t, db.Create(&model.User{Id: 5, Username: "batch-api-5", AffCode: "batch-api-5"}).Error)
	require.NoError(t, db.Create(&model.User{Id: 6, Username: "batch-api-6", AffCode: "batch-api-6"}).Error)

	success, message := postBatchBind(t, router, map[string]any{"user_ids": []int{5, 5, 6}, "plan_id": plan.Id})

	require.True(t, success, message)
	for _, userId := range []int{5, 6} {
		var count int64
		require.NoError(t, db.Model(&model.UserSubscription{}).Where("user_id = ? AND plan_id = ?", userId, plan.Id).Count(&count).Error)
		assert.EqualValues(t, 1, count)
	}
}
