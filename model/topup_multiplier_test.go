package model

import (
	"math"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withTopupMultiplier 设置充值倍率并在测试结束后恢复，避免污染其他用例。
func withTopupMultiplier(t *testing.T, multiplier float64) {
	t.Helper()
	setting := operation_setting.GetPaymentSetting()
	previous := setting.TopupUsdMultiplier
	setting.TopupUsdMultiplier = multiplier
	t.Cleanup(func() {
		setting.TopupUsdMultiplier = previous
	})
}

func createTopupMultiplierUser(t *testing.T, id int) {
	t.Helper()
	user := &User{
		Id:       id,
		Username: "topup_multiplier_user",
		Status:   common.UserStatusEnabled,
		Quota:    0,
	}
	require.NoError(t, DB.Create(user).Error)
}

func getTopupMultiplierUserQuota(t *testing.T, id int) int {
	t.Helper()
	var user User
	require.NoError(t, DB.Where("id = ?", id).First(&user).Error)
	return user.Quota
}

func TestTopupQuotaFromUSD_AppliesMultiplier(t *testing.T) {
	tests := []struct {
		name       string
		multiplier float64
		amountUSD  float64
		want       int
	}{
		{
			name:       "default multiplier keeps existing behavior",
			multiplier: 1,
			amountUSD:  10,
			want:       int(10 * common.QuotaPerUnit),
		},
		{
			name:       "one to seven multiplier credits seven times",
			multiplier: 7,
			amountUSD:  10,
			want:       int(10 * common.QuotaPerUnit * 7),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			withTopupMultiplier(t, tc.multiplier)
			assert.Equal(t, tc.want, TopupQuotaFromUSD(tc.amountUSD))
		})
	}
}

func TestSimulateTopUp_CreditsMultiplierAndKeepsOrderInUSD(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)

	createTopupMultiplierUser(t, 7001)

	quotaAdded, err := SimulateTopUp(7001, 10, "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, int(10*common.QuotaPerUnit*7), quotaAdded)
	assert.Equal(t, int(10*common.QuotaPerUnit*7), getTopupMultiplierUserQuota(t, 7001))

	var topUp TopUp
	require.NoError(t, DB.Where("user_id = ?", 7001).First(&topUp).Error)
	assert.Equal(t, int64(10), topUp.Amount, "订单金额字段必须保持美元原值")
	assert.Equal(t, 10.0, topUp.Money, "订单支付金额字段必须保持美元原值")
	assert.Equal(t, common.TopUpStatusSuccess, topUp.Status)
	assert.Equal(t, PaymentProviderTest, topUp.PaymentProvider)
}

func TestSimulateTopUp_RejectsInvalidAmount(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)
	createTopupMultiplierUser(t, 7002)

	invalidAmounts := []float64{0, -1, math.NaN(), math.Inf(1), maxSimulatedTopupAmountUSD + 1}
	for _, amount := range invalidAmounts {
		_, err := SimulateTopUp(7002, amount, "127.0.0.1")
		require.Error(t, err, "amount %v should be rejected", amount)
	}
	assert.Zero(t, getTopupMultiplierUserQuota(t, 7002))
}

func TestRecharge_Stripe_AppliesMultiplier(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)
	createTopupMultiplierUser(t, 7003)

	topUp := &TopUp{
		UserId:          7003,
		Amount:          10,
		Money:           10,
		TradeNo:         "stripe-multiplier-1",
		PaymentMethod:   PaymentMethodStripe,
		PaymentProvider: PaymentProviderStripe,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	require.NoError(t, Recharge(topUp.TradeNo, "cus_test", "127.0.0.1"))
	assert.Equal(t, int(10*common.QuotaPerUnit*7), getTopupMultiplierUserQuota(t, 7003))

	var stored TopUp
	require.NoError(t, DB.Where("trade_no = ?", topUp.TradeNo).First(&stored).Error)
	assert.Equal(t, int64(10), stored.Amount)
	assert.Equal(t, 10.0, stored.Money)
}

func TestManualCompleteTopUp_NonStripe_AppliesMultiplier(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)
	createTopupMultiplierUser(t, 7004)

	topUp := &TopUp{
		UserId:          7004,
		Amount:          10,
		Money:           10,
		TradeNo:         "epay-multiplier-1",
		PaymentMethod:   "alipay",
		PaymentProvider: PaymentProviderEpay,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	require.NoError(t, ManualCompleteTopUp(topUp.TradeNo, "127.0.0.1"))
	assert.Equal(t, int(10*common.QuotaPerUnit*7), getTopupMultiplierUserQuota(t, 7004))
}

func TestRechargeCreem_AppliesMultiplierToQuotaValue(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)
	createTopupMultiplierUser(t, 7005)

	// Creem 的 Amount 已经是产品配置的额度值，不应再乘 QuotaPerUnit。
	const productQuota int64 = 1000000
	topUp := &TopUp{
		UserId:          7005,
		Amount:          productQuota,
		Money:           10,
		TradeNo:         "creem-multiplier-1",
		PaymentMethod:   PaymentMethodCreem,
		PaymentProvider: PaymentProviderCreem,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	require.NoError(t, RechargeCreem(topUp.TradeNo, "", "", "127.0.0.1"))
	assert.Equal(t, int(productQuota*7), getTopupMultiplierUserQuota(t, 7005))
}

func TestRechargeWaffo_AppliesMultiplier(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)
	createTopupMultiplierUser(t, 7006)

	topUp := &TopUp{
		UserId:          7006,
		Amount:          10,
		Money:           10,
		TradeNo:         "waffo-multiplier-1",
		PaymentMethod:   PaymentMethodWaffo,
		PaymentProvider: PaymentProviderWaffo,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	require.NoError(t, RechargeWaffo(topUp.TradeNo, "127.0.0.1"))
	assert.Equal(t, int(10*common.QuotaPerUnit*7), getTopupMultiplierUserQuota(t, 7006))
}

func TestRechargeWaffoPancake_AppliesMultiplier(t *testing.T) {
	truncateTables(t)
	withTopupMultiplier(t, 7)
	createTopupMultiplierUser(t, 7007)

	topUp := &TopUp{
		UserId:          7007,
		Amount:          10,
		Money:           10,
		TradeNo:         "waffo-pancake-multiplier-1",
		PaymentMethod:   PaymentMethodWaffoPancake,
		PaymentProvider: PaymentProviderWaffoPancake,
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	require.NoError(t, RechargeWaffoPancake(topUp.TradeNo))
	assert.Equal(t, int(10*common.QuotaPerUnit*7), getTopupMultiplierUserQuota(t, 7007))
}
