package service

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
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
	"testing"
	"time"

	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testAlipayPKI struct {
	appPrivKey        *rsa.PrivateKey
	appPrivPKCS8Base  string
	alipayPrivKey     *rsa.PrivateKey
	alipayPubBase64   string
	appCertPEM        string
	alipayPubCertPEM  string
	rootBundlePEM     string
	expectedAppSN     string
	expectedAlipaySN  string
	expectedRootChain string
}

func generateTestAlipayPKI(t *testing.T) testAlipayPKI {
	t.Helper()

	rootKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	rootTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1001),
		Subject: pkix.Name{
			Country:            []string{"CN"},
			Organization:       []string{"Ant Financial"},
			OrganizationalUnit: []string{"Certification Authority"},
			CommonName:         "Ant Financial Certification Authority Class 1 R1",
		},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	require.NoError(t, err)
	rootCert, err := x509.ParseCertificate(rootDER)
	require.NoError(t, err)
	rootPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER}))

	// Non-RSA ECDSA cert in root bundle must be ignored by parseAlipayRootCertSN (matches Alipay official rule)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	ecTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(9999),
		Subject:               pkix.Name{CommonName: "Non-RSA Root"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	ecDER, err := x509.CreateCertificate(rand.Reader, ecTmpl, ecTmpl, &ecKey.PublicKey, ecKey)
	require.NoError(t, err)
	ecPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ecDER}))

	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	appPKCS8, err := x509.MarshalPKCS8PrivateKey(appKey)
	require.NoError(t, err)
	appTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(20261220),
		Subject: pkix.Name{
			Country:      []string{"CN"},
			Organization: []string{"Test Merchant"},
			CommonName:   "2021006107660379",
		},
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter:  time.Now().Add(24 * time.Hour),
		KeyUsage:  x509.KeyUsageDigitalSignature,
	}
	appDER, err := x509.CreateCertificate(rand.Reader, appTmpl, rootCert, &appKey.PublicKey, rootKey)
	require.NoError(t, err)
	appCert, err := x509.ParseCertificate(appDER)
	require.NoError(t, err)
	appCertPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: appDER}))

	alipayKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	alipayPubDER, err := x509.MarshalPKIXPublicKey(&alipayKey.PublicKey)
	require.NoError(t, err)
	alipayTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(888888),
		Subject: pkix.Name{
			Country:      []string{"CN"},
			Organization: []string{"Alipay"},
			CommonName:   "Alipay Public Cert",
		},
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter:  time.Now().Add(24 * time.Hour),
		KeyUsage:  x509.KeyUsageDigitalSignature,
	}
	alipayDER, err := x509.CreateCertificate(rand.Reader, alipayTmpl, rootCert, &alipayKey.PublicKey, rootKey)
	require.NoError(t, err)
	alipayCert, err := x509.ParseCertificate(alipayDER)
	require.NoError(t, err)
	alipayCertPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: alipayDER}))

	return testAlipayPKI{
		appPrivKey:        appKey,
		appPrivPKCS8Base:  base64.StdEncoding.EncodeToString(appPKCS8),
		alipayPrivKey:     alipayKey,
		alipayPubBase64:   base64.StdEncoding.EncodeToString(alipayPubDER),
		appCertPEM:        appCertPEM,
		alipayPubCertPEM:  alipayCertPEM,
		rootBundlePEM:     ecPEM + "\n" + rootPEM,
		expectedAppSN:     computeAlipayCertSN(appCert),
		expectedAlipaySN:  computeAlipayCertSN(alipayCert),
		expectedRootChain: computeAlipayCertSN(rootCert),
	}
}

func signRawJSONForTest(t *testing.T, priv *rsa.PrivateKey, rawJSON string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(rawJSON))
	sig, err := rsa.SignPKCS1v15(rand.Reader, priv, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(sig)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAlipayCertModePreCreateQueryNotifyAndHotReload(t *testing.T) {
	pki := generateTestAlipayPKI(t)

	origAppID := setting.AlipayAppId
	origSignMode := setting.AlipaySignMode
	origPrivKey := setting.AlipayPrivateKey
	origAppCert := setting.AlipayAppCert
	origPubCert := setting.AlipayPublicCert
	origRootCert := setting.AlipayRootCert
	origTransport := alipayTransportOverrideForTest
	t.Cleanup(func() {
		setting.AlipayAppId = origAppID
		setting.AlipaySignMode = origSignMode
		setting.AlipayPrivateKey = origPrivKey
		setting.AlipayAppCert = origAppCert
		setting.AlipayPublicCert = origPubCert
		setting.AlipayRootCert = origRootCert
		alipayTransportOverrideForTest = origTransport
		alipayClientMu.Lock()
		cachedAlipayClient = nil
		cachedAlipayFingerprint = ""
		alipayClientMu.Unlock()
	})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		assert.Equal(t, "2021006107660379", r.FormValue("app_id"))
		assert.Equal(t, pki.expectedAppSN, r.FormValue("app_cert_sn"))
		assert.Equal(t, pki.expectedRootChain, r.FormValue("alipay_root_cert_sn"))

		// Verify outgoing RSA2 signature produced by AlipayClient
		keys := make([]string, 0, len(r.PostForm))
		for k := range r.PostForm {
			if k == "sign" || r.PostForm.Get(k) == "" {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var content strings.Builder
		for i, k := range keys {
			if i > 0 {
				content.WriteByte('&')
			}
			content.WriteString(k + "=" + r.PostForm.Get(k))
		}
		require.NoError(t, verifyAlipayRSA2Signature(&pki.appPrivKey.PublicKey, []byte(content.String()), r.FormValue("sign")))

		switch r.FormValue("method") {
		case "alipay.trade.precreate":
			assert.Equal(t, "https://api.example.com/api/alipay/notify", r.FormValue("notify_url"))
			node := `{"code":"10000","msg":"Success","out_trade_no":"ALIPAY_TOPUP_1_123","qr_code":"https://qr.alipay.com/bax0123456"}`
			sig := signRawJSONForTest(t, pki.alipayPrivKey, node)
			_, _ = fmt.Fprintf(w, `{"alipay_trade_precreate_response":%s,"alipay_cert_sn":%q,"sign":%q}`, node, pki.expectedAlipaySN, sig)
		case "alipay.trade.query":
			node := `{"code":"10000","msg":"Success","out_trade_no":"ALIPAY_TOPUP_1_123","trade_no":"2026122022001","trade_status":"TRADE_SUCCESS","total_amount":"73.00","buyer_user_id":"2088001"}`
			sig := signRawJSONForTest(t, pki.alipayPrivKey, node)
			_, _ = fmt.Fprintf(w, `{"alipay_trade_query_response":%s,"alipay_cert_sn":%q,"sign":%q}`, node, pki.expectedAlipaySN, sig)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	})

	setting.AlipayAppId = "2021006107660379"
	setting.AlipaySignMode = setting.AlipaySignModeCert
	setting.AlipayPrivateKey = pki.appPrivPKCS8Base
	setting.AlipayAppCert = pki.appCertPEM
	setting.AlipayPublicCert = pki.alipayPubCertPEM
	setting.AlipayRootCert = pki.rootBundlePEM
	alipayTransportOverrideForTest = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Result(), nil
	})

	client1, err := GetAlipayClient()
	require.NoError(t, err)
	assert.Equal(t, pki.expectedAppSN, client1.AppCertSN())
	assert.Equal(t, pki.expectedRootChain, client1.RootCertSN())

	preRes, err := AlipayPreCreate(context.Background(), AlipayPreCreateParams{
		OutTradeNo:  "ALIPAY_TOPUP_1_123",
		Subject:     "钱包余额充值",
		TotalAmount: "73.00",
		NotifyURL:   "https://api.example.com/api/alipay/notify",
	})
	require.NoError(t, err)
	assert.Equal(t, "https://qr.alipay.com/bax0123456", preRes.QRCode)

	queryRes, err := AlipayQueryTrade(context.Background(), "ALIPAY_TOPUP_1_123")
	require.NoError(t, err)
	assert.Equal(t, AlipayTradeStatusTradeSuccess, queryRes.TradeStatus)
	assert.Equal(t, "73.00", queryRes.TotalAmount)

	// Verify async notification signature verification (sign & sign_type excluded)
	notifyValues := url.Values{
		"app_id":         {"2021006107660379"},
		"out_trade_no":   {"ALIPAY_TOPUP_1_123"},
		"trade_no":       {"2026122022001"},
		"trade_status":   {"TRADE_SUCCESS"},
		"total_amount":   {"73.00"},
		"alipay_cert_sn": {pki.expectedAlipaySN},
		"sign_type":      {"RSA2"},
	}
	toSign := map[string]string{
		"app_id":         "2021006107660379",
		"out_trade_no":   "ALIPAY_TOPUP_1_123",
		"trade_no":       "2026122022001",
		"trade_status":   "TRADE_SUCCESS",
		"total_amount":   "73.00",
		"alipay_cert_sn": pki.expectedAlipaySN,
	}
	notifySig, err := signAlipayParamsRSA2(pki.alipayPrivKey, toSign)
	require.NoError(t, err)
	notifyValues.Set("sign", notifySig)

	notification, err := AlipayVerifyNotification(notifyValues)
	require.NoError(t, err)
	assert.Equal(t, "ALIPAY_TOPUP_1_123", notification.OutTradeNo)
	assert.Equal(t, "73.00", notification.TotalAmount)

	// Tampering total_amount must fail signature check
	notifyValues.Set("total_amount", "0.01")
	_, err = AlipayVerifyNotification(notifyValues)
	require.Error(t, err)

	// Changing AppId must trigger hot-reload of cached client
	setting.AlipayAppId = "2021009999999999"
	client2, err := GetAlipayClient()
	require.NoError(t, err)
	assert.NotSame(t, client1, client2)
	assert.Equal(t, "2021009999999999", client2.AppID())
}
