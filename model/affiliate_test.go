package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func createAffiliateUser(t *testing.T, id int, inviterId int) *User {
	t.Helper()
	user := &User{
		Id:        id,
		Username:  "affiliate_user_" + common.GetRandomString(8),
		Status:    common.UserStatusEnabled,
		Quota:     0,
		InviterId: inviterId,
		AffCode:   "afft" + common.GetRandomString(8),
	}
	require.NoError(t, DB.Create(user).Error)
	return user
}

func getAffiliateUser(t *testing.T, id int) User {
	t.Helper()
	var user User
	require.NoError(t, DB.Where("id = ?", id).First(&user).Error)
	return user
}

// withAffTopupCommissionRate 设置提成比例和合规确认状态，并在测试结束后恢复。
func withAffTopupCommissionRate(t *testing.T, rate float64, complianceConfirmed bool) {
	t.Helper()
	setting := operation_setting.GetPaymentSetting()
	previousRate := setting.AffTopupCommissionRate
	previousCompliance := setting.ComplianceConfirmed
	previousVersion := setting.ComplianceTermsVersion
	setting.AffTopupCommissionRate = rate
	setting.ComplianceConfirmed = complianceConfirmed
	setting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
	t.Cleanup(func() {
		setting.AffTopupCommissionRate = previousRate
		setting.ComplianceConfirmed = previousCompliance
		setting.ComplianceTermsVersion = previousVersion
	})
}

func TestAffiliateTablesMigrateAndStoreRecords(t *testing.T) {
	truncateTables(t)
	createAffiliateUser(t, 8101, 0)
	createAffiliateUser(t, 8102, 8101)

	require.NoError(t, DB.Create(&AffCommissionRecord{
		UserId:          8101,
		InviteeUserId:   8102,
		CreditedQuota:   10,
		CommissionQuota: 1,
		CreatedAt:       100,
	}).Error)
	require.NoError(t, DB.Create(&AffTransferRecord{UserId: 8101, TransferQuota: 1, CreatedAt: 100}).Error)

	var commission AffCommissionRecord
	require.NoError(t, DB.Where("user_id = ?", 8101).First(&commission).Error)
	assert.Equal(t, 8102, commission.InviteeUserId)
	assert.Equal(t, 10, commission.CreditedQuota)
	assert.Equal(t, 1, commission.CommissionQuota)

	var transfer AffTransferRecord
	require.NoError(t, DB.Where("user_id = ?", 8101).First(&transfer).Error)
	assert.Equal(t, 1, transfer.TransferQuota)
}

func TestGrantAffTopupCommission(t *testing.T) {
	tests := []struct {
		name                string
		rate                float64
		complianceConfirmed bool
		creditedQuota       int
		wantCommission      int
	}{
		{name: "ten percent of credited quota", rate: 0.1, complianceConfirmed: true, creditedQuota: 5_000_000, wantCommission: 500_000},
		{name: "fraction is truncated", rate: 0.1, complianceConfirmed: true, creditedQuota: 5_000_003, wantCommission: 500_000},
		{name: "zero rate grants nothing", rate: 0, complianceConfirmed: true, creditedQuota: 5_000_000, wantCommission: 0},
		{name: "compliance not confirmed grants nothing", rate: 0.1, complianceConfirmed: false, creditedQuota: 5_000_000, wantCommission: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			truncateTables(t)
			withAffTopupCommissionRate(t, tc.rate, tc.complianceConfirmed)
			inviter := createAffiliateUser(t, 8201, 0)
			invitee := createAffiliateUser(t, 8202, inviter.Id)

			var granted affTopupCommission
			err := DB.Transaction(func(tx *gorm.DB) error {
				var err error
				granted, err = grantAffTopupCommission(tx, invitee.Id, tc.creditedQuota, "trade-1")
				return err
			})
			require.NoError(t, err)

			assert.Equal(t, tc.wantCommission, granted.CommissionQuota)
			if tc.wantCommission > 0 {
				assert.Equal(t, inviter.Id, granted.InviterId)
				assert.Equal(t, invitee.Id, granted.InviteeId)
			}
			updated := getAffiliateUser(t, inviter.Id)
			assert.Equal(t, tc.wantCommission, updated.AffQuota, "提成应进入推广账户")
			assert.Equal(t, tc.wantCommission, updated.AffHistoryQuota)
			assert.Zero(t, updated.Quota, "提成不应直接进入可用余额")
			assert.Zero(t, getAffiliateUser(t, invitee.Id).AffQuota, "被邀请人不应获得提成")

			var count int64
			require.NoError(t, DB.Model(&AffCommissionRecord{}).Where("user_id = ?", inviter.Id).Count(&count).Error)
			assert.EqualValues(t, map[bool]int64{true: 1, false: 0}[tc.wantCommission > 0], count)
		})
	}
}

func TestGrantAffTopupCommission_WithoutInviterGrantsNothing(t *testing.T) {
	truncateTables(t)
	withAffTopupCommissionRate(t, 0.1, true)
	createAffiliateUser(t, 8301, 0) // 没有邀请人

	var granted affTopupCommission
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		granted, err = grantAffTopupCommission(tx, 8301, 5_000_000, "")
		return err
	})
	require.NoError(t, err)
	assert.Zero(t, granted.CommissionQuota)

	var count int64
	require.NoError(t, DB.Model(&AffCommissionRecord{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestManualCompleteTopUp_GrantsCommissionOnce(t *testing.T) {
	truncateTables(t)
	withAffTopupCommissionRate(t, 0.1, true)
	inviter := createAffiliateUser(t, 8401, 0)
	invitee := createAffiliateUser(t, 8402, inviter.Id)

	topUp := &TopUp{
		UserId:          invitee.Id,
		Amount:          10,
		Money:           10,
		TradeNo:         "affiliate-manual-1",
		PaymentMethod:   "alipay",
		PaymentProvider: PaymentProviderEpay,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	require.NoError(t, ManualCompleteTopUp(topUp.TradeNo, "127.0.0.1"))
	assert.Equal(t, int(10*common.QuotaPerUnit*0.1), getAffiliateUser(t, inviter.Id).AffQuota, "邀请人应获得到账额度 10% 的提成")

	// 重复补单是幂等的，不应再次发放提成
	require.NoError(t, ManualCompleteTopUp(topUp.TradeNo, "127.0.0.1"))
	assert.Equal(t, int(10*common.QuotaPerUnit*0.1), getAffiliateUser(t, inviter.Id).AffQuota, "重复补单不应重复发放提成")

	var count int64
	require.NoError(t, DB.Model(&AffCommissionRecord{}).Where("user_id = ?", inviter.Id).Count(&count).Error)
	assert.EqualValues(t, 1, count)
	assert.Equal(t, int(10*common.QuotaPerUnit), getAffiliateUser(t, invitee.Id).Quota, "被邀请人应获得全额充值额度")
}

func TestSimulateTopUp_DoesNotGrantCommission(t *testing.T) {
	truncateTables(t)
	withAffTopupCommissionRate(t, 0.1, true)
	inviter := createAffiliateUser(t, 8501, 0)
	invitee := createAffiliateUser(t, 8502, inviter.Id)

	_, err := SimulateTopUp(invitee.Id, 10, "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, int(10*common.QuotaPerUnit), getAffiliateUser(t, invitee.Id).Quota)
	assert.Zero(t, getAffiliateUser(t, inviter.Id).AffQuota, "模拟充值不应给邀请人发放提成")

	var count int64
	require.NoError(t, DB.Model(&AffCommissionRecord{}).Count(&count).Error)
	assert.Zero(t, count)
}

func TestTransferAffQuotaToQuota_RecordsTransfer(t *testing.T) {
	truncateTables(t)
	inviter := createAffiliateUser(t, 8601, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Updates(map[string]interface{}{
		"aff_quota": 3 * int(common.QuotaPerUnit),
		"quota":     0,
	}).Error)

	user := getAffiliateUser(t, inviter.Id)
	require.NoError(t, user.TransferAffQuotaToQuota(int(common.QuotaPerUnit)))

	updated := getAffiliateUser(t, inviter.Id)
	assert.Equal(t, int(common.QuotaPerUnit), updated.Quota, "转入的额度应进入可用余额")
	assert.Equal(t, 2*int(common.QuotaPerUnit), updated.AffQuota, "推广账户余额应相应减少")

	var records []AffTransferRecord
	require.NoError(t, DB.Where("user_id = ?", inviter.Id).Find(&records).Error)
	require.Len(t, records, 1)
	assert.Equal(t, int(common.QuotaPerUnit), records[0].TransferQuota)
}

func TestTransferAffQuotaToQuota_InsufficientQuotaRecordsNothing(t *testing.T) {
	truncateTables(t)
	inviter := createAffiliateUser(t, 8602, 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("aff_quota", int(common.QuotaPerUnit)).Error)

	user := getAffiliateUser(t, inviter.Id)
	require.Error(t, user.TransferAffQuotaToQuota(3*int(common.QuotaPerUnit)))

	updated := getAffiliateUser(t, inviter.Id)
	assert.Equal(t, int(common.QuotaPerUnit), updated.AffQuota, "推广账户余额不应变化")
	assert.Zero(t, updated.Quota)

	var count int64
	require.NoError(t, DB.Model(&AffTransferRecord{}).Where("user_id = ?", inviter.Id).Count(&count).Error)
	assert.Zero(t, count, "转入失败时不应生成转入记录")
}

func TestGetAffCommissionRecords_ReturnsOwnRecordsNewestFirst(t *testing.T) {
	truncateTables(t)
	inviter := createAffiliateUser(t, 8701, 0)
	other := createAffiliateUser(t, 8702, 0)
	invitee := createAffiliateUser(t, 8703, inviter.Id)
	removedInviteeId := 9999 // 已不存在的被邀请人

	insert := func(userId, inviteeId, commission int, createdAt int64) {
		require.NoError(t, DB.Create(&AffCommissionRecord{
			UserId:          userId,
			InviteeUserId:   inviteeId,
			CreditedQuota:   10 * int(common.QuotaPerUnit),
			CommissionQuota: commission,
			CreatedAt:       createdAt,
		}).Error)
	}
	insert(inviter.Id, invitee.Id, 1, 100)
	insert(inviter.Id, removedInviteeId, 2, 300)
	insert(inviter.Id, invitee.Id, 3, 200)
	insert(other.Id, invitee.Id, 4, 400)

	pageInfo := &common.PageInfo{Page: 1, PageSize: 10}
	records, total, err := GetAffCommissionRecords(inviter.Id, pageInfo)
	require.NoError(t, err)

	assert.EqualValues(t, 3, total, "只统计当前用户自己的记录")
	require.Len(t, records, 3)
	assert.EqualValues(t, []int{2, 3, 1}, []int{records[0].CommissionQuota, records[1].CommissionQuota, records[2].CommissionQuota}, "按时间倒序")
	assert.Equal(t, "", records[0].InviteeName, "被邀请人已不存在时用户名为空")
	assert.Equal(t, invitee.Username, records[1].InviteeName)
	assert.Equal(t, invitee.Username, records[2].InviteeName)
}

func TestGetAffTransferRecords_ReturnsOwnRecordsNewestFirst(t *testing.T) {
	truncateTables(t)
	user := createAffiliateUser(t, 8711, 0)
	other := createAffiliateUser(t, 8712, 0)

	insert := func(userId, quota int, createdAt int64) {
		require.NoError(t, DB.Create(&AffTransferRecord{UserId: userId, TransferQuota: quota, CreatedAt: createdAt}).Error)
	}
	insert(user.Id, 1, 300)
	insert(user.Id, 2, 100)
	insert(other.Id, 4, 400)

	pageInfo := &common.PageInfo{Page: 1, PageSize: 10}
	records, total, err := GetAffTransferRecords(user.Id, pageInfo)
	require.NoError(t, err)

	assert.EqualValues(t, 2, total)
	require.Len(t, records, 2)
	assert.EqualValues(t, []int{1, 2}, []int{records[0].TransferQuota, records[1].TransferQuota}, "按时间倒序")
}
