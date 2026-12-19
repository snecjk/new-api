package service

import (
	"bytes"
	"context"
	"crypto"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const (
	AlipayProdGatewayURL    = "https://openapi.alipay.com/gateway.do"
	AlipaySandboxGatewayURL = "https://openapi-sandbox.dl.alipaydev.com/gateway.do"

	AlipayTradeStatusWaitBuyerPay  = "WAIT_BUYER_PAY"
	AlipayTradeStatusTradeClosed   = "TRADE_CLOSED"
	AlipayTradeStatusTradeSuccess  = "TRADE_SUCCESS"
	AlipayTradeStatusTradeFinished = "TRADE_FINISHED"
)

var (
	alipayCSTZone = time.FixedZone("CST", 8*3600)

	alipayClientMu          sync.RWMutex
	cachedAlipayClient      *AlipayClient
	cachedAlipayFingerprint string

	// alipayGatewayOverrideForTest and alipayTransportOverrideForTest are used by unit tests.
	alipayGatewayOverrideForTest   string
	alipayTransportOverrideForTest http.RoundTripper
)

type AlipayConfig struct {
	AppID      string
	SignMode   string
	Sandbox    bool
	PrivateKey string
	AppCert    string
	PublicCert string
	RootCert   string
	PublicKey  string
	GatewayURL string
}

type AlipayClient struct {
	appID           string
	signMode        string
	gatewayURL      string
	privateKey      *rsa.PrivateKey
	alipayPublicKey *rsa.PublicKey
	appCertSN       string
	alipayCertSN    string
	rootCertSN      string
	httpClient      *http.Client
}

type AlipayPreCreateParams struct {
	OutTradeNo     string
	Subject        string
	TotalAmount    string
	NotifyURL      string
	TimeoutExpress string
}

type AlipayPreCreateResult struct {
	OutTradeNo string `json:"out_trade_no"`
	QRCode     string `json:"qr_code"`
}

type AlipayTradeQueryResult struct {
	OutTradeNo  string `json:"out_trade_no"`
	TradeNo     string `json:"trade_no"`
	TradeStatus string `json:"trade_status"`
	TotalAmount string `json:"total_amount"`
	BuyerUserID string `json:"buyer_user_id"`
	BuyerOpenID string `json:"buyer_open_id"`
}

type AlipayNotification struct {
	AppID       string `json:"app_id"`
	NotifyID    string `json:"notify_id"`
	NotifyType  string `json:"notify_type"`
	OutTradeNo  string `json:"out_trade_no"`
	TradeNo     string `json:"trade_no"`
	TradeStatus string `json:"trade_status"`
	TotalAmount string `json:"total_amount"`
	BuyerID     string `json:"buyer_id"`
	BuyerOpenID string `json:"buyer_open_id"`
}

type alipayGatewayCommonResponse struct {
	Code    string `json:"code"`
	Msg     string `json:"msg"`
	SubCode string `json:"sub_code"`
	SubMsg  string `json:"sub_msg"`
}

// EffectiveAlipayUnitPrice returns the CNY price per 1 USD topup/subscription unit.
// Falls back to operation_setting.Price when AlipayUnitPrice is not explicitly positive.
func EffectiveAlipayUnitPrice() float64 {
	if setting.AlipayUnitPrice > 0 {
		return setting.AlipayUnitPrice
	}
	if operation_setting.Price > 0 {
		return operation_setting.Price
	}
	return 1.0
}

func currentAlipayConfig() AlipayConfig {
	signMode := strings.TrimSpace(setting.AlipaySignMode)
	if signMode != setting.AlipaySignModeKey {
		signMode = setting.AlipaySignModeCert
	}
	gatewayURL := AlipayProdGatewayURL
	if setting.AlipaySandbox {
		gatewayURL = AlipaySandboxGatewayURL
	}
	if alipayGatewayOverrideForTest != "" {
		gatewayURL = alipayGatewayOverrideForTest
	}
	return AlipayConfig{
		AppID:      strings.TrimSpace(setting.AlipayAppId),
		SignMode:   signMode,
		Sandbox:    setting.AlipaySandbox,
		PrivateKey: strings.TrimSpace(setting.AlipayPrivateKey),
		AppCert:    strings.TrimSpace(setting.AlipayAppCert),
		PublicCert: strings.TrimSpace(setting.AlipayPublicCert),
		RootCert:   strings.TrimSpace(setting.AlipayRootCert),
		PublicKey:  strings.TrimSpace(setting.AlipayPublicKey),
		GatewayURL: gatewayURL,
	}
}

func (cfg AlipayConfig) fingerprint() string {
	h := sha256.New()
	for _, part := range []string{
		cfg.AppID,
		cfg.SignMode,
		fmt.Sprintf("%t", cfg.Sandbox),
		cfg.GatewayURL,
		cfg.PrivateKey,
		cfg.AppCert,
		cfg.PublicCert,
		cfg.RootCert,
		cfg.PublicKey,
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func NewAlipayClient(cfg AlipayConfig) (*AlipayClient, error) {
	if strings.TrimSpace(cfg.AppID) == "" {
		return nil, errors.New("支付宝 AppID 未配置")
	}
	privKey, err := parseAlipayRSAPrivateKey(cfg.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("解析支付宝应用私钥失败: %w", err)
	}

	gatewayURL := strings.TrimSpace(cfg.GatewayURL)
	if gatewayURL == "" {
		if cfg.Sandbox {
			gatewayURL = AlipaySandboxGatewayURL
		} else {
			gatewayURL = AlipayProdGatewayURL
		}
	}

	signMode := strings.TrimSpace(cfg.SignMode)
	if signMode != setting.AlipaySignModeKey {
		signMode = setting.AlipaySignModeCert
	}

	httpClient := &http.Client{Timeout: 15 * time.Second}
	if alipayTransportOverrideForTest != nil {
		httpClient.Transport = alipayTransportOverrideForTest
	}

	client := &AlipayClient{
		appID:      strings.TrimSpace(cfg.AppID),
		signMode:   signMode,
		gatewayURL: gatewayURL,
		privateKey: privKey,
		httpClient: httpClient,
	}

	if signMode == setting.AlipaySignModeKey {
		pubKey, err := parseAlipayRSAPublicKey(cfg.PublicKey)
		if err != nil {
			return nil, fmt.Errorf("解析支付宝公钥失败: %w", err)
		}
		client.alipayPublicKey = pubKey
		return client, nil
	}

	_, appCertSN, err := parseAlipayCertificateAndSN(cfg.AppCert)
	if err != nil {
		return nil, fmt.Errorf("解析应用公钥证书失败: %w", err)
	}
	alipayPubCert, alipayCertSN, err := parseAlipayCertificateAndSN(cfg.PublicCert)
	if err != nil {
		return nil, fmt.Errorf("解析支付宝公钥证书失败: %w", err)
	}
	rsaPub, ok := alipayPubCert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("支付宝公钥证书不是有效的 RSA 公钥")
	}
	rootCertSN, err := parseAlipayRootCertSN(cfg.RootCert)
	if err != nil {
		return nil, fmt.Errorf("解析支付宝根证书失败: %w", err)
	}

	client.appCertSN = appCertSN
	client.alipayCertSN = alipayCertSN
	client.rootCertSN = rootCertSN
	client.alipayPublicKey = rsaPub
	return client, nil
}

// SetAlipayHTTPTransportForTest overrides the HTTP transport used by AlipayClient in tests
// and returns a restore callback that resets both transport and cached client state.
func SetAlipayHTTPTransportForTest(rt http.RoundTripper) func() {
	prev := alipayTransportOverrideForTest
	alipayTransportOverrideForTest = rt
	alipayClientMu.Lock()
	cachedAlipayClient = nil
	cachedAlipayFingerprint = ""
	alipayClientMu.Unlock()
	return func() {
		alipayTransportOverrideForTest = prev
		alipayClientMu.Lock()
		cachedAlipayClient = nil
		cachedAlipayFingerprint = ""
		alipayClientMu.Unlock()
	}
}

// GetAlipayClient returns a cached AlipayClient and transparently rebuilds it whenever settings change.
func GetAlipayClient() (*AlipayClient, error) {
	cfg := currentAlipayConfig()
	fp := cfg.fingerprint()

	alipayClientMu.RLock()
	if cachedAlipayClient != nil && cachedAlipayFingerprint == fp {
		c := cachedAlipayClient
		alipayClientMu.RUnlock()
		return c, nil
	}
	alipayClientMu.RUnlock()

	client, err := NewAlipayClient(cfg)
	if err != nil {
		return nil, err
	}

	alipayClientMu.Lock()
	cachedAlipayClient = client
	cachedAlipayFingerprint = fp
	alipayClientMu.Unlock()
	return client, nil
}

func (c *AlipayClient) AppID() string {
	return c.appID
}

func (c *AlipayClient) AppCertSN() string {
	return c.appCertSN
}

func (c *AlipayClient) RootCertSN() string {
	return c.rootCertSN
}

func AlipayPreCreate(ctx context.Context, params AlipayPreCreateParams) (*AlipayPreCreateResult, error) {
	client, err := GetAlipayClient()
	if err != nil {
		return nil, err
	}
	return client.PreCreate(ctx, params)
}

func AlipayQueryTrade(ctx context.Context, outTradeNo string) (*AlipayTradeQueryResult, error) {
	client, err := GetAlipayClient()
	if err != nil {
		return nil, err
	}
	return client.QueryTrade(ctx, outTradeNo)
}

func AlipayVerifyNotification(form url.Values) (*AlipayNotification, error) {
	client, err := GetAlipayClient()
	if err != nil {
		return nil, err
	}
	return client.VerifyNotification(form)
}

func (c *AlipayClient) PreCreate(ctx context.Context, params AlipayPreCreateParams) (*AlipayPreCreateResult, error) {
	if strings.TrimSpace(params.OutTradeNo) == "" || strings.TrimSpace(params.TotalAmount) == "" {
		return nil, errors.New("缺少商户单号或交易金额")
	}
	timeout := strings.TrimSpace(params.TimeoutExpress)
	if timeout == "" {
		timeout = "15m"
	}
	bizContent := map[string]string{
		"out_trade_no":    params.OutTradeNo,
		"total_amount":    params.TotalAmount,
		"subject":         params.Subject,
		"timeout_express": timeout,
	}
	rawNode, err := c.doExecute(ctx, "alipay.trade.precreate", bizContent, params.NotifyURL, "alipay_trade_precreate_response")
	if err != nil {
		return nil, err
	}
	var res AlipayPreCreateResult
	if err := common.Unmarshal(rawNode, &res); err != nil {
		return nil, fmt.Errorf("解析预下单响应失败: %w", err)
	}
	if strings.TrimSpace(res.QRCode) == "" {
		return nil, errors.New("支付宝未返回有效的二维码链接")
	}
	return &res, nil
}

func (c *AlipayClient) QueryTrade(ctx context.Context, outTradeNo string) (*AlipayTradeQueryResult, error) {
	if strings.TrimSpace(outTradeNo) == "" {
		return nil, errors.New("缺少商户单号")
	}
	bizContent := map[string]string{
		"out_trade_no": strings.TrimSpace(outTradeNo),
	}
	rawNode, err := c.doExecute(ctx, "alipay.trade.query", bizContent, "", "alipay_trade_query_response")
	if err != nil {
		return nil, err
	}
	var res AlipayTradeQueryResult
	if err := common.Unmarshal(rawNode, &res); err != nil {
		return nil, fmt.Errorf("解析订单查询响应失败: %w", err)
	}
	return &res, nil
}

func (c *AlipayClient) VerifyNotification(form url.Values) (*AlipayNotification, error) {
	if len(form) == 0 {
		return nil, errors.New("通知参数为空")
	}
	sign := strings.TrimSpace(form.Get("sign"))
	if sign == "" {
		return nil, errors.New("缺少通知签名")
	}
	if c.signMode == setting.AlipaySignModeCert && c.alipayCertSN != "" {
		if certSN := strings.TrimSpace(form.Get("alipay_cert_sn")); certSN != "" && certSN != c.alipayCertSN {
			return nil, errors.New("支付宝公钥证书序列号不匹配")
		}
	}

	keys := make([]string, 0, len(form))
	for k := range form {
		if k == "sign" || k == "sign_type" {
			continue
		}
		if form.Get(k) == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf strings.Builder
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte('&')
		}
		buf.WriteString(k)
		buf.WriteByte('=')
		buf.WriteString(form.Get(k))
	}

	if err := verifyAlipayRSA2Signature(c.alipayPublicKey, []byte(buf.String()), sign); err != nil {
		return nil, fmt.Errorf("支付宝异步通知验签失败: %w", err)
	}

	notification := &AlipayNotification{
		AppID:       strings.TrimSpace(form.Get("app_id")),
		NotifyID:    strings.TrimSpace(form.Get("notify_id")),
		NotifyType:  strings.TrimSpace(form.Get("notify_type")),
		OutTradeNo:  strings.TrimSpace(form.Get("out_trade_no")),
		TradeNo:     strings.TrimSpace(form.Get("trade_no")),
		TradeStatus: strings.TrimSpace(form.Get("trade_status")),
		TotalAmount: strings.TrimSpace(form.Get("total_amount")),
		BuyerID:     strings.TrimSpace(form.Get("buyer_id")),
		BuyerOpenID: strings.TrimSpace(form.Get("buyer_open_id")),
	}
	if notification.AppID != c.appID {
		return nil, fmt.Errorf("通知 app_id 不匹配: expected=%s actual=%s", c.appID, notification.AppID)
	}
	return notification, nil
}

func (c *AlipayClient) doExecute(
	ctx context.Context,
	method string,
	bizContent any,
	notifyURL string,
	responseField string,
) ([]byte, error) {
	bizBytes, err := common.Marshal(bizContent)
	if err != nil {
		return nil, err
	}

	params := map[string]string{
		"app_id":      c.appID,
		"method":      method,
		"format":      "JSON",
		"charset":     "utf-8",
		"sign_type":   "RSA2",
		"timestamp":   time.Now().In(alipayCSTZone).Format("2006-01-02 15:04:05"),
		"version":     "1.0",
		"biz_content": string(bizBytes),
	}
	if strings.TrimSpace(notifyURL) != "" {
		params["notify_url"] = strings.TrimSpace(notifyURL)
	}
	if c.signMode == setting.AlipaySignModeCert {
		params["app_cert_sn"] = c.appCertSN
		params["alipay_root_cert_sn"] = c.rootCertSN
	}

	sign, err := signAlipayParamsRSA2(c.privateKey, params)
	if err != nil {
		return nil, err
	}
	params["sign"] = sign

	formValues := url.Values{}
	for k, v := range params {
		if v != "" {
			formValues.Set(k, v)
		}
	}

	endpoint := c.gatewayURL
	if strings.Contains(endpoint, "?") {
		endpoint += "&charset=utf-8"
	} else {
		endpoint += "?charset=utf-8"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(formValues.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=utf-8")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求支付宝网关失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("读取支付宝响应失败: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("支付宝网关返回 HTTP %d", resp.StatusCode)
	}

	rawNode, ok := extractAlipayJSONFieldRaw(body, responseField)
	if !ok {
		return nil, errors.New("支付宝响应缺少结果节点")
	}

	var envelope map[string]any
	if err := common.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("解析支付宝外层响应失败: %w", err)
	}
	respSign, _ := envelope["sign"].(string)
	if c.signMode == setting.AlipaySignModeCert && c.alipayCertSN != "" {
		if respCertSN, ok := envelope["alipay_cert_sn"].(string); ok && respCertSN != "" && respCertSN != c.alipayCertSN {
			return nil, errors.New("支付宝响应公钥证书序列号不匹配")
		}
	}

	var commonResp alipayGatewayCommonResponse
	if err := common.Unmarshal(rawNode, &commonResp); err != nil {
		return nil, fmt.Errorf("解析支付宝网关状态码失败: %w", err)
	}

	if respSign != "" {
		if err := verifyAlipayRSA2Signature(c.alipayPublicKey, rawNode, respSign); err != nil {
			return nil, fmt.Errorf("支付宝网关响应验签失败: %w", err)
		}
	}

	if commonResp.Code != "10000" {
		detail := commonResp.SubMsg
		if detail == "" {
			detail = commonResp.Msg
		}
		code := commonResp.SubCode
		if code == "" {
			code = commonResp.Code
		}
		return nil, fmt.Errorf("支付宝网关业务错误 [%s]: %s", code, detail)
	}

	if respSign == "" {
		return nil, errors.New("支付宝成功响应缺少签名")
	}

	return rawNode, nil
}

func signAlipayParamsRSA2(privateKey *rsa.PrivateKey, params map[string]string) (string, error) {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k == "sign" || v == "" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf strings.Builder
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte('&')
		}
		buf.WriteString(k)
		buf.WriteByte('=')
		buf.WriteString(params[k])
	}

	digest := sha256.Sum256([]byte(buf.String()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func verifyAlipayRSA2Signature(pubKey *rsa.PublicKey, payload []byte, base64Sign string) error {
	if pubKey == nil {
		return errors.New("未初始化支付宝公钥")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(base64Sign))
	if err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	return rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, digest[:], sig)
}

func parseAlipayRSAPrivateKey(raw string) (*rsa.PrivateKey, error) {
	der, err := decodePEMOrBase64DER(raw)
	if err != nil {
		return nil, err
	}
	if keyAny, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		rsaKey, ok := keyAny.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("PKCS8 私钥不是 RSA 类型")
		}
		return rsaKey, nil
	}
	rsaKey, err := x509.ParsePKCS1PrivateKey(der)
	if err != nil {
		return nil, errors.New("私钥既不是合法的 PKCS8 也不是 PKCS1 RSA 格式")
	}
	return rsaKey, nil
}

func parseAlipayRSAPublicKey(raw string) (*rsa.PublicKey, error) {
	der, err := decodePEMOrBase64DER(raw)
	if err != nil {
		return nil, err
	}
	if pubAny, err := x509.ParsePKIXPublicKey(der); err == nil {
		rsaPub, ok := pubAny.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("PKIX 公钥不是 RSA 类型")
		}
		return rsaPub, nil
	}
	rsaPub, err := x509.ParsePKCS1PublicKey(der)
	if err != nil {
		return nil, errors.New("公钥不是合法的 RSA 格式")
	}
	return rsaPub, nil
}

func decodePEMOrBase64DER(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("密钥内容为空")
	}
	if strings.Contains(trimmed, "-----BEGIN") {
		block, _ := pem.Decode([]byte(trimmed))
		if block == nil {
			return nil, errors.New("PEM 格式解析失败")
		}
		return block.Bytes, nil
	}
	var clean strings.Builder
	clean.Grow(len(trimmed))
	for _, r := range trimmed {
		if r != ' ' && r != '\n' && r != '\r' && r != '\t' {
			clean.WriteRune(r)
		}
	}
	return base64.StdEncoding.DecodeString(clean.String())
}

func computeAlipayCertSN(cert *x509.Certificate) string {
	sum := md5.Sum([]byte(cert.Issuer.String() + cert.SerialNumber.String()))
	return hex.EncodeToString(sum[:])
}

func parseAlipayCertificateAndSN(pemText string) (*x509.Certificate, string, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemText)))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, "", errors.New("未找到有效的 CERTIFICATE PEM 数据块")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, "", err
	}
	return cert, computeAlipayCertSN(cert), nil
}

func parseAlipayRootCertSN(pemText string) (string, error) {
	rest := []byte(strings.TrimSpace(pemText))
	if len(rest) == 0 {
		return "", errors.New("根证书内容为空")
	}
	var sns []string
	for len(rest) > 0 {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		if cert.SignatureAlgorithm == x509.SHA256WithRSA || cert.SignatureAlgorithm == x509.SHA1WithRSA {
			sns = append(sns, computeAlipayCertSN(cert))
		}
	}
	if len(sns) == 0 {
		return "", errors.New("根证书链中未找到有效的 RSA 签名证书")
	}
	return strings.Join(sns, "_"), nil
}

// extractAlipayJSONFieldRaw slices out the exact raw JSON object value for a top-level field
// so RSA2 signature verification runs against the exact bytes signed by Alipay gateway.
func extractAlipayJSONFieldRaw(raw []byte, fieldName string) ([]byte, bool) {
	needle := []byte(`"` + fieldName + `"`)
	idx := bytes.Index(raw, needle)
	if idx < 0 {
		return nil, false
	}
	pos := idx + len(needle)
	for pos < len(raw) && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == '\r' || raw[pos] == '\n') {
		pos++
	}
	if pos >= len(raw) || raw[pos] != ':' {
		return nil, false
	}
	pos++
	for pos < len(raw) && (raw[pos] == ' ' || raw[pos] == '\t' || raw[pos] == '\r' || raw[pos] == '\n') {
		pos++
	}
	if pos >= len(raw) || raw[pos] != '{' {
		return nil, false
	}

	start := pos
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(raw); i++ {
		ch := raw[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return raw[start : i+1], true
			}
		}
	}
	return nil, false
}
