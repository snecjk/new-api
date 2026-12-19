package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func confirmPaymentComplianceForTest(t *testing.T) {
	t.Helper()
	paymentSetting := operation_setting.GetPaymentSetting()
	originalConfirmed := paymentSetting.ComplianceConfirmed
	originalTermsVersion := paymentSetting.ComplianceTermsVersion
	t.Cleanup(func() {
		paymentSetting.ComplianceConfirmed = originalConfirmed
		paymentSetting.ComplianceTermsVersion = originalTermsVersion
	})
	paymentSetting.ComplianceConfirmed = true
	paymentSetting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
}

func TestStripeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPISecret := setting.StripeApiSecret
	originalWebhookSecret := setting.StripeWebhookSecret
	originalPriceID := setting.StripePriceId
	t.Cleanup(func() {
		setting.StripeApiSecret = originalAPISecret
		setting.StripeWebhookSecret = originalWebhookSecret
		setting.StripePriceId = originalPriceID
	})

	setting.StripeWebhookSecret = ""
	setting.StripeApiSecret = "sk_test_123"
	setting.StripePriceId = "price_123"
	require.False(t, isStripeWebhookEnabled())

	setting.StripeWebhookSecret = "whsec_test"
	require.True(t, isStripeWebhookEnabled())

	setting.StripePriceId = ""
	require.False(t, isStripeWebhookEnabled())
}

func TestCreemWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalAPIKey := setting.CreemApiKey
	originalProducts := setting.CreemProducts
	originalWebhookSecret := setting.CreemWebhookSecret
	t.Cleanup(func() {
		setting.CreemApiKey = originalAPIKey
		setting.CreemProducts = originalProducts
		setting.CreemWebhookSecret = originalWebhookSecret
	})

	setting.CreemWebhookSecret = ""
	setting.CreemApiKey = "creem_api_key"
	setting.CreemProducts = `[{"productId":"prod_123"}]`
	require.False(t, isCreemWebhookEnabled())

	setting.CreemWebhookSecret = "creem_secret"
	require.True(t, isCreemWebhookEnabled())

	setting.CreemProducts = "[]"
	require.False(t, isCreemWebhookEnabled())
}

func TestWaffoWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalEnabled := setting.WaffoEnabled
	originalSandbox := setting.WaffoSandbox
	originalAPIKey := setting.WaffoApiKey
	originalPrivateKey := setting.WaffoPrivateKey
	originalPublicCert := setting.WaffoPublicCert
	originalSandboxAPIKey := setting.WaffoSandboxApiKey
	originalSandboxPrivateKey := setting.WaffoSandboxPrivateKey
	originalSandboxPublicCert := setting.WaffoSandboxPublicCert
	t.Cleanup(func() {
		setting.WaffoEnabled = originalEnabled
		setting.WaffoSandbox = originalSandbox
		setting.WaffoApiKey = originalAPIKey
		setting.WaffoPrivateKey = originalPrivateKey
		setting.WaffoPublicCert = originalPublicCert
		setting.WaffoSandboxApiKey = originalSandboxAPIKey
		setting.WaffoSandboxPrivateKey = originalSandboxPrivateKey
		setting.WaffoSandboxPublicCert = originalSandboxPublicCert
	})

	setting.WaffoEnabled = true
	setting.WaffoSandbox = false
	setting.WaffoApiKey = ""
	setting.WaffoPrivateKey = "private"
	setting.WaffoPublicCert = "public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoApiKey = "api"
	require.True(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = false
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoEnabled = true
	setting.WaffoSandbox = true
	setting.WaffoSandboxApiKey = ""
	setting.WaffoSandboxPrivateKey = "sandbox_private"
	setting.WaffoSandboxPublicCert = "sandbox_public"
	require.False(t, isWaffoWebhookEnabled())

	setting.WaffoSandboxApiKey = "sandbox_api"
	require.True(t, isWaffoWebhookEnabled())
}

func TestWaffoPancakeWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalMerchantID := setting.WaffoPancakeMerchantID
	originalPrivateKey := setting.WaffoPancakePrivateKey
	originalProductID := setting.WaffoPancakeProductID
	t.Cleanup(func() {
		setting.WaffoPancakeMerchantID = originalMerchantID
		setting.WaffoPancakePrivateKey = originalPrivateKey
		setting.WaffoPancakeProductID = originalProductID
	})

	// Presence of all three credentials enables the gateway. Webhook public
	// keys are bundled in the SDK and there is no separate Enabled toggle —
	// clear any of the three fields to disable.
	setting.WaffoPancakeMerchantID = ""
	setting.WaffoPancakePrivateKey = "private"
	setting.WaffoPancakeProductID = "product"
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeMerchantID = "merchant"
	require.True(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = ""
	require.False(t, isWaffoPancakeWebhookEnabled())

	setting.WaffoPancakeProductID = "product"
	setting.WaffoPancakePrivateKey = ""
	require.False(t, isWaffoPancakeWebhookEnabled())
}

func TestEpayWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	confirmPaymentComplianceForTest(t)
	originalPayAddress := operation_setting.PayAddress
	originalEpayID := operation_setting.EpayId
	originalEpayKey := operation_setting.EpayKey
	originalPayMethods := operation_setting.PayMethods
	t.Cleanup(func() {
		operation_setting.PayAddress = originalPayAddress
		operation_setting.EpayId = originalEpayID
		operation_setting.EpayKey = originalEpayKey
		operation_setting.PayMethods = originalPayMethods
	})

	operation_setting.PayAddress = "https://pay.example.com"
	operation_setting.EpayId = "epay_id"
	operation_setting.EpayKey = ""
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	require.False(t, isEpayWebhookEnabled())

	operation_setting.EpayKey = "epay_key"
	require.True(t, isEpayWebhookEnabled())

	operation_setting.PayMethods = nil
	require.False(t, isEpayWebhookEnabled())
}

func TestAlipayWebhookEnabledRequiresTopUpAndWebhookConfig(t *testing.T) {
	paymentSetting := operation_setting.GetPaymentSetting()
	origConfirmed := paymentSetting.ComplianceConfirmed
	origVersion := paymentSetting.ComplianceTermsVersion
	origEnabled := setting.AlipayEnabled
	origSignMode := setting.AlipaySignMode
	origAppID := setting.AlipayAppId
	origPrivKey := setting.AlipayPrivateKey
	origAppCert := setting.AlipayAppCert
	origPubCert := setting.AlipayPublicCert
	origRootCert := setting.AlipayRootCert
	origPubKey := setting.AlipayPublicKey
	t.Cleanup(func() {
		paymentSetting.ComplianceConfirmed = origConfirmed
		paymentSetting.ComplianceTermsVersion = origVersion
		setting.AlipayEnabled = origEnabled
		setting.AlipaySignMode = origSignMode
		setting.AlipayAppId = origAppID
		setting.AlipayPrivateKey = origPrivKey
		setting.AlipayAppCert = origAppCert
		setting.AlipayPublicCert = origPubCert
		setting.AlipayRootCert = origRootCert
		setting.AlipayPublicKey = origPubKey
	})

	cases := []struct {
		name      string
		compliant bool
		enabled   bool
		signMode  string
		appID     string
		privKey   string
		appCert   string
		pubCert   string
		rootCert  string
		pubKey    string
		want      bool
	}{
		{
			name:      "cert mode fully configured and compliant",
			compliant: true,
			enabled:   true,
			signMode:  setting.AlipaySignModeCert,
			appID:     "2021006107660379",
			privKey:   "priv-key",
			appCert:   "app-cert",
			pubCert:   "alipay-pub-cert",
			rootCert:  "alipay-root-cert",
			want:      true,
		},
		{
			name:      "cert mode disabled when compliance not confirmed",
			compliant: false,
			enabled:   true,
			signMode:  setting.AlipaySignModeCert,
			appID:     "2021006107660379",
			privKey:   "priv-key",
			appCert:   "app-cert",
			pubCert:   "alipay-pub-cert",
			rootCert:  "alipay-root-cert",
			want:      false,
		},
		{
			name:      "cert mode disabled when toggle off",
			compliant: true,
			enabled:   false,
			signMode:  setting.AlipaySignModeCert,
			appID:     "2021006107660379",
			privKey:   "priv-key",
			appCert:   "app-cert",
			pubCert:   "alipay-pub-cert",
			rootCert:  "alipay-root-cert",
			want:      false,
		},
		{
			name:      "cert mode disabled when missing root cert",
			compliant: true,
			enabled:   true,
			signMode:  setting.AlipaySignModeCert,
			appID:     "2021006107660379",
			privKey:   "priv-key",
			appCert:   "app-cert",
			pubCert:   "alipay-pub-cert",
			rootCert:  "   ",
			want:      false,
		},
		{
			name:      "key mode enabled with public key",
			compliant: true,
			enabled:   true,
			signMode:  setting.AlipaySignModeKey,
			appID:     "2021006107660379",
			privKey:   "priv-key",
			pubKey:    "alipay-pub-key",
			want:      true,
		},
		{
			name:      "key mode disabled without public key",
			compliant: true,
			enabled:   true,
			signMode:  setting.AlipaySignModeKey,
			appID:     "2021006107660379",
			privKey:   "priv-key",
			pubKey:    "",
			want:      false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			paymentSetting.ComplianceConfirmed = tc.compliant
			paymentSetting.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
			setting.AlipayEnabled = tc.enabled
			setting.AlipaySignMode = tc.signMode
			setting.AlipayAppId = tc.appID
			setting.AlipayPrivateKey = tc.privKey
			setting.AlipayAppCert = tc.appCert
			setting.AlipayPublicCert = tc.pubCert
			setting.AlipayRootCert = tc.rootCert
			setting.AlipayPublicKey = tc.pubKey

			assert.Equal(t, tc.want, isAlipayTopUpEnabled())
			assert.Equal(t, tc.want, isAlipayWebhookEnabled())
		})
	}
}

func TestAlipayOptionMaskingAndConfiguredFlags(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevDB := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Option{}))
	model.DB = db

	origPrivKey := setting.AlipayPrivateKey
	origPubKey := setting.AlipayPublicKey
	origAppCert := setting.AlipayAppCert
	origSignMode := setting.AlipaySignMode
	origMinTopUp := setting.AlipayMinTopUp
	origOptionMap := common.OptionMap
	t.Cleanup(func() {
		model.DB = prevDB
		setting.AlipayPrivateKey = origPrivKey
		setting.AlipayPublicKey = origPubKey
		setting.AlipayAppCert = origAppCert
		setting.AlipaySignMode = origSignMode
		setting.AlipayMinTopUp = origMinTopUp
		common.OptionMapRWMutex.Lock()
		common.OptionMap = origOptionMap
		common.OptionMapRWMutex.Unlock()
	})

	setting.AlipayPrivateKey = ""
	setting.AlipayPublicKey = ""
	setting.AlipayAppCert = ""
	model.InitOptionMap()

	require.NoError(t, model.UpdateOption("AlipayPrivateKey", "SUPER_SECRET_PRIVATE_KEY"))
	require.NoError(t, model.UpdateOption("AlipayAppCert", "-----BEGIN CERTIFICATE-----\nCERTDATA\n-----END CERTIFICATE-----"))
	require.NoError(t, model.UpdateOption("AlipaySignMode", "invalid_fallback_to_cert"))
	require.NoError(t, model.UpdateOption("AlipayMinTopUp", "0"))
	assert.Equal(t, setting.AlipaySignModeCert, setting.AlipaySignMode)
	assert.Equal(t, 1, setting.AlipayMinTopUp)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
	GetOptions(c)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Success bool            `json:"success"`
		Data    []*model.Option `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)

	optMap := make(map[string]string, len(resp.Data))
	for _, opt := range resp.Data {
		optMap[opt.Key] = opt.Value
	}

	_, hasPriv := optMap["AlipayPrivateKey"]
	_, hasPub := optMap["AlipayPublicKey"]
	assert.False(t, hasPriv, "AlipayPrivateKey must never be exposed by GetOptions")
	assert.False(t, hasPub, "AlipayPublicKey must never be exposed by GetOptions")
	assert.Equal(t, "true", optMap["AlipayPrivateKeyConfigured"])
	assert.Equal(t, "false", optMap["AlipayPublicKeyConfigured"])
	assert.Contains(t, optMap["AlipayAppCert"], "BEGIN CERTIFICATE")
	assert.NotContains(t, w.Body.String(), "SUPER_SECRET_PRIVATE_KEY")

	// Reject direct writes to derived read-only flags
	wUpdate := httptest.NewRecorder()
	cUpdate, _ := gin.CreateTestContext(wUpdate)
	cUpdate.Request = httptest.NewRequest(
		http.MethodPut,
		"/api/option/",
		bytes.NewBufferString(`{"key":"AlipayPrivateKeyConfigured","value":"false"}`),
	)
	UpdateOption(cUpdate)
	var updateResp struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(wUpdate.Body.Bytes(), &updateResp))
	assert.False(t, updateResp.Success)
}
