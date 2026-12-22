package operation_setting

import (
	"math"

	"github.com/QuantumNous/new-api/setting/config"
)

type PaymentSetting struct {
	AmountOptions  []int           `json:"amount_options"`
	AmountDiscount map[int]float64 `json:"amount_discount"` // 充值金额对应的折扣，例如 100 元 0.9 表示 100 元充值享受 9 折优惠

	ComplianceConfirmed    bool   `json:"compliance_confirmed"`
	ComplianceTermsVersion string `json:"compliance_terms_version"`
	ComplianceConfirmedAt  int64  `json:"compliance_confirmed_at"`
	ComplianceConfirmedBy  int    `json:"compliance_confirmed_by"`
	ComplianceConfirmedIP  string `json:"compliance_confirmed_ip"`

	// TopupUsdMultiplier 充值美元金额 → 额度倍率，默认 1（如 7 表示充值 10 美元入账相当于 70 美元额度）
	TopupUsdMultiplier float64 `json:"topup_usd_multiplier"`

	// AffTopupCommissionRate 被邀请人每笔充值到账后，邀请人获得的提成占该笔到账额度的比例（0.1 表示 10%），默认 0 即不提成
	AffTopupCommissionRate float64 `json:"aff_topup_commission_rate"`
}

const CurrentComplianceTermsVersion = "v1"

// 默认配置
var paymentSetting = PaymentSetting{
	AmountOptions:  []int{10, 20, 50, 100, 200, 500},
	AmountDiscount: map[int]float64{},
	// 默认倍率 1，不改变现有充值行为
	TopupUsdMultiplier: 1.0,
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("payment_setting", &paymentSetting)
}

func GetPaymentSetting() *PaymentSetting {
	return &paymentSetting
}

// GetTopupUsdMultiplier 返回充值 USD 倍率，默认 1（不改变现有行为）。
// 读取失败或值非法（<=0 或非数字）时回退为 1，并记录错误日志。
func GetTopupUsdMultiplier() float64 {
	v := paymentSetting.TopupUsdMultiplier
	if v <= 0 {
		// 倍率必须为正，非法值回退默认 1
		return 1.0
	}
	return v
}

// GetAffTopupCommissionRate 返回充值提成比例，默认 0（不提成）。
// 值非法（小于 0、大于 1 或 NaN）时回退为 0，避免发放负数或超过到账额度的提成。
func GetAffTopupCommissionRate() float64 {
	v := paymentSetting.AffTopupCommissionRate
	if v < 0 || v > 1 || math.IsNaN(v) {
		return 0
	}
	return v
}

func IsPaymentComplianceConfirmed() bool {
	return paymentSetting.ComplianceConfirmed &&
		paymentSetting.ComplianceTermsVersion == CurrentComplianceTermsVersion
}
