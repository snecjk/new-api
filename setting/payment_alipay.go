package setting

const (
	AlipaySignModeCert = "cert"
	AlipaySignModeKey  = "key"
)

var (
	AlipayEnabled    bool
	AlipaySandbox    bool
	AlipaySignMode   string  = AlipaySignModeCert
	AlipayAppId      string
	AlipayPrivateKey string
	AlipayAppCert    string
	AlipayPublicCert string
	AlipayRootCert   string
	AlipayPublicKey  string
	AlipayUnitPrice  float64 = 0
	AlipayMinTopUp   int     = 1
)
