package controller

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type controllerAlipayTestEnv struct {
	alipayPrivKey *rsa.PrivateKey
	queryStatus   string
	queryAmount   string
	mu            sync.RWMutex
}

type controllerRoundTripFunc func(*http.Request) (*http.Response, error)

func (f controllerRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func setupAlipayControllerTestEnv(t *testing.T) *controllerAlipayTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	confirmPaymentComplianceForTest(t)

	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false

	// Shared in-memory SQLite across goroutines for concurrent idempotency test
	dsn := fmt.Sprintf("file:alipay_ctrl_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)

	require.NoError(t, db.AutoMigrate(
		&model.User{},
		&model.TopUp{},
		&model.Log{},
		&model.SubscriptionPlan{},
		&model.SubscriptionRPMTier{},
		&model.UserSubscription{},
		&model.SubscriptionOrder{},
	))
	model.DB, model.LOG_DB = db, db

	rootKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Alipay Root CA", Organization: []string{"Ant Financial"}, Country: []string{"CN"}},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	require.NoError(t, err)
	rootCert, err := x509.ParseCertificate(rootDER)
	require.NoError(t, err)

	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	appPKCS8, err := x509.MarshalPKCS8PrivateKey(appKey)
	require.NoError(t, err)
	appTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "2021006107660379"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	appDER, err := x509.CreateCertificate(rand.Reader, appTmpl, rootCert, &appKey.PublicKey, rootKey)
	require.NoError(t, err)

	alipayKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	alipayTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "Alipay Cert"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	alipayDER, err := x509.CreateCertificate(rand.Reader, alipayTmpl, rootCert, &alipayKey.PublicKey, rootKey)
	require.NoError(t, err)

	origEnabled := setting.AlipayEnabled
	origSignMode := setting.AlipaySignMode
	origAppID := setting.AlipayAppId
	origPriv := setting.AlipayPrivateKey
	origAppCert := setting.AlipayAppCert
	origPubCert := setting.AlipayPublicCert
	origRootCert := setting.AlipayRootCert
	origUnitPrice := setting.AlipayUnitPrice
	origMinTopUp := setting.AlipayMinTopUp
	origPrice := operation_setting.Price

	setting.AlipayEnabled = true
	setting.AlipaySignMode = setting.AlipaySignModeCert
	setting.AlipayAppId = "2021006107660379"
	setting.AlipayPrivateKey = base64.StdEncoding.EncodeToString(appPKCS8)
	setting.AlipayAppCert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: appDER}))
	setting.AlipayPublicCert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: alipayDER}))
	setting.AlipayRootCert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER}))
	setting.AlipayUnitPrice = 0
	setting.AlipayMinTopUp = 2
	operation_setting.Price = 7.3

	env := &controllerAlipayTestEnv{
		alipayPrivKey: alipayKey,
		queryStatus:   service.AlipayTradeStatusWaitBuyerPay,
		queryAmount:   "73.00",
	}

	restoreTransport := service.SetAlipayHTTPTransportForTest(controllerRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		_ = req.ParseForm()
		var biz map[string]string
		_ = common.UnmarshalJsonStr(req.FormValue("biz_content"), &biz)
		outTradeNo := biz["out_trade_no"]

		switch req.FormValue("method") {
		case "alipay.trade.precreate":
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","out_trade_no":%q,"qr_code":"https://qr.alipay.com/bax_test_qr"}`, outTradeNo)
			digest := sha256.Sum256([]byte(node))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, alipayKey, crypto.SHA256, digest[:])
			_, _ = fmt.Fprintf(rec, `{"alipay_trade_precreate_response":%s,"sign":%q}`, node, base64.StdEncoding.EncodeToString(sig))
		case "alipay.trade.query":
			env.mu.RLock()
			st := env.queryStatus
			amt := env.queryAmount
			env.mu.RUnlock()
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","out_trade_no":%q,"trade_no":"20261220999","trade_status":%q,"total_amount":%q}`, outTradeNo, st, amt)
			digest := sha256.Sum256([]byte(node))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, alipayKey, crypto.SHA256, digest[:])
			_, _ = fmt.Fprintf(rec, `{"alipay_trade_query_response":%s,"sign":%q}`, node, base64.StdEncoding.EncodeToString(sig))
		}
		return rec.Result(), nil
	}))

	t.Cleanup(func() {
		restoreTransport()
		_ = sqlDB.Close()
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.RedisEnabled = oldRedis
		setting.AlipayEnabled = origEnabled
		setting.AlipaySignMode = origSignMode
		setting.AlipayAppId = origAppID
		setting.AlipayPrivateKey = origPriv
		setting.AlipayAppCert = origAppCert
		setting.AlipayPublicCert = origPubCert
		setting.AlipayRootCert = origRootCert
		setting.AlipayUnitPrice = origUnitPrice
		setting.AlipayMinTopUp = origMinTopUp
		operation_setting.Price = origPrice
	})

	return env
}

func (env *controllerAlipayTestEnv) buildSignedNotifyForm(t *testing.T, outTradeNo, totalAmount, tradeStatus string) url.Values {
	t.Helper()
	fields := map[string]string{
		"app_id":       "2021006107660379",
		"out_trade_no": outTradeNo,
		"trade_no":     "202612208888",
		"trade_status": tradeStatus,
		"total_amount": totalAmount,
	}
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(k + "=" + fields[k])
	}
	digest := sha256.Sum256([]byte(sb.String()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, env.alipayPrivKey, crypto.SHA256, digest[:])
	require.NoError(t, err)

	form := url.Values{}
	for k, v := range fields {
		form.Set(k, v)
	}
	form.Set("sign_type", "RSA2")
	form.Set("sign", base64.StdEncoding.EncodeToString(sig))
	return form
}

func TestAlipayTopUpPayTamperProtectionAndConcurrentIdempotency(t *testing.T) {
	env := setupAlipayControllerTestEnv(t)

	user := &model.User{Username: "alipay_buyer", Group: "default", Status: common.UserStatusEnabled, Quota: 0}
	require.NoError(t, model.DB.Create(user).Error)

	// 1. Below AlipayMinTopUp (2) must be rejected
	wLow := httptest.NewRecorder()
	cLow, _ := gin.CreateTestContext(wLow)
	cLow.Set("id", user.Id)
	cLow.Request = httptest.NewRequest(http.MethodPost, "/api/user/alipay/pay", bytes.NewBufferString(`{"amount":1}`))
	cLow.Request.Header.Set("Content-Type", "application/json")
	RequestAlipayPay(cLow)
	assert.Contains(t, wLow.Body.String(), `"message":"error"`)

	// 2. Valid topup of 10 USD @ Price 7.3 => 73.00 CNY
	wPay := httptest.NewRecorder()
	cPay, _ := gin.CreateTestContext(wPay)
	cPay.Set("id", user.Id)
	cPay.Request = httptest.NewRequest(http.MethodPost, "/api/user/alipay/pay", bytes.NewBufferString(`{"amount":10}`))
	cPay.Request.Header.Set("Content-Type", "application/json")
	RequestAlipayPay(cPay)

	var payResp struct {
		Message string `json:"message"`
		Data    struct {
			TradeNo   string `json:"trade_no"`
			QRCode    string `json:"qr_code"`
			PayMoney  string `json:"pay_money"`
			ExpiresAt int64  `json:"expires_at"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(wPay.Body.Bytes(), &payResp))
	require.Equal(t, "success", payResp.Message)
	assert.Equal(t, "73.00", payResp.Data.PayMoney)
	assert.Equal(t, "https://qr.alipay.com/bax_test_qr", payResp.Data.QRCode)
	require.True(t, strings.HasPrefix(payResp.Data.TradeNo, "ALIPAY_TOPUP_"))

	// 3. Signed webhook with mismatched total_amount ("0.01" vs "73.00") MUST fail and grant 0 quota
	badForm := env.buildSignedNotifyForm(t, payResp.Data.TradeNo, "0.01", "TRADE_SUCCESS")
	wBad := httptest.NewRecorder()
	cBad, _ := gin.CreateTestContext(wBad)
	cBad.Request = httptest.NewRequest(http.MethodPost, "/api/alipay/notify", strings.NewReader(badForm.Encode()))
	cBad.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	AlipayNotify(cBad)
	assert.Equal(t, "fail", wBad.Body.String())

	var checkUser model.User
	require.NoError(t, model.DB.First(&checkUser, user.Id).Error)
	assert.Equal(t, 0, checkUser.Quota)

	// 4. Two concurrent valid webhooks for "73.00" must both return "success" and credit quota ONCE
	goodForm := env.buildSignedNotifyForm(t, payResp.Data.TradeNo, "73.00", "TRADE_SUCCESS")
	var wg sync.WaitGroup
	bodies := make([]string, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/alipay/notify", strings.NewReader(goodForm.Encode()))
			c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			AlipayNotify(c)
			bodies[idx] = w.Body.String()
		}(i)
	}
	wg.Wait()
	assert.Equal(t, []string{"success", "success"}, bodies)

	require.NoError(t, model.DB.First(&checkUser, user.Id).Error)
	assert.Equal(t, model.TopupQuotaFromUSD(10), checkUser.Quota)
}

func TestAlipayOrderStatusOwnershipAndActiveQueryFallback(t *testing.T) {
	env := setupAlipayControllerTestEnv(t)

	owner := &model.User{Username: "owner_u", AffCode: "OWN1", Group: "default", Status: common.UserStatusEnabled}
	other := &model.User{Username: "other_u", AffCode: "OTH2", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(owner).Error)
	require.NoError(t, model.DB.Create(other).Error)

	topUp := &model.TopUp{
		UserId:          owner.Id,
		Amount:          10,
		Money:           73.00,
		TradeNo:         "ALIPAY_TOPUP_1_QUERY_FALLBACK",
		PaymentMethod:   model.PaymentMethodAlipay,
		PaymentProvider: model.PaymentProviderAlipay,
		CreateTime:      time.Now().Unix(),
		Status:          common.TopUpStatusPending,
	}
	require.NoError(t, topUp.Insert())

	// Cross-user polling must be rejected
	wOther := httptest.NewRecorder()
	cOther, _ := gin.CreateTestContext(wOther)
	cOther.Set("id", other.Id)
	cOther.Request = httptest.NewRequest(http.MethodGet, "/api/user/alipay/status?trade_no="+topUp.TradeNo, nil)
	GetAlipayOrderStatus(cOther)
	assert.Contains(t, wOther.Body.String(), `"success":false`)

	// Simulate payment completed on Alipay while webhook never arrived; active query must settle it
	env.mu.Lock()
	env.queryStatus = service.AlipayTradeStatusTradeSuccess
	env.queryAmount = "73.00"
	env.mu.Unlock()

	wOwner := httptest.NewRecorder()
	cOwner, _ := gin.CreateTestContext(wOwner)
	cOwner.Set("id", owner.Id)
	cOwner.Request = httptest.NewRequest(http.MethodGet, "/api/user/alipay/status?trade_no="+topUp.TradeNo+"&force=1", nil)
	GetAlipayOrderStatus(cOwner)

	var statusResp struct {
		Success bool `json:"success"`
		Data    struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(wOwner.Body.Bytes(), &statusResp))
	require.True(t, statusResp.Success)
	assert.Equal(t, common.TopUpStatusSuccess, statusResp.Data.Status)

	var updatedOwner model.User
	require.NoError(t, model.DB.First(&updatedOwner, owner.Id).Error)
	assert.Equal(t, model.TopupQuotaFromUSD(10), updatedOwner.Quota)
}

func TestAlipaySubscriptionPurchaseCurrencyConversionAndCompletion(t *testing.T) {
	env := setupAlipayControllerTestEnv(t)

	buyer := &model.User{Username: "sub_buyer", Group: "default", Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(buyer).Error)

	plan := &model.SubscriptionPlan{
		Title:         "Pro Monthly",
		PriceAmount:   10.0,
		TotalAmount:   5000000,
		DurationUnit:  model.SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       true,
	}
	require.NoError(t, model.DB.Create(plan).Error)

	wSub := httptest.NewRecorder()
	cSub, _ := gin.CreateTestContext(wSub)
	cSub.Set("id", buyer.Id)
	cSub.Request = httptest.NewRequest(
		http.MethodPost,
		"/api/subscription/alipay/pay",
		bytes.NewBufferString(fmt.Sprintf(`{"plan_id":%d}`, plan.Id)),
	)
	cSub.Request.Header.Set("Content-Type", "application/json")
	SubscriptionRequestAlipayPay(cSub)

	var subResp struct {
		Message string `json:"message"`
		Data    struct {
			TradeNo  string `json:"trade_no"`
			QRCode   string `json:"qr_code"`
			PayMoney string `json:"pay_money"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(wSub.Body.Bytes(), &subResp))
	require.Equal(t, "success", subResp.Message)
	// $10.00 plan * 7.3 CNY/USD = 73.00 CNY
	assert.Equal(t, "73.00", subResp.Data.PayMoney)
	require.True(t, strings.HasPrefix(subResp.Data.TradeNo, "ALIPAY_SUB_"))

	notifyForm := env.buildSignedNotifyForm(t, subResp.Data.TradeNo, "73.00", "TRADE_SUCCESS")
	wNotify := httptest.NewRecorder()
	cNotify, _ := gin.CreateTestContext(wNotify)
	cNotify.Request = httptest.NewRequest(http.MethodPost, "/api/alipay/notify", strings.NewReader(notifyForm.Encode()))
	cNotify.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	AlipayNotify(cNotify)
	assert.Equal(t, "success", wNotify.Body.String())

	count, err := model.CountUserSubscriptionsByPlan(buyer.Id, plan.Id)
	require.NoError(t, err)
	assert.Equal(t, int64(1), count)
}
