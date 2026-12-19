# Proposal

## Why

当前系统虽已内置第三方易支付（EPay）及海外支付网关（Stripe、Creem、Waffo），但缺少对**支付宝官方直连「订单码支付 / 当面付扫码」（`alipay.trade.precreate`）**的原生支持。对于拥有国内营业执照与支付宝商户号的运营者而言，依赖第三方易支付中转存在资金结算风险、额外抽成及外部服务可用性隐患；新增原生支付宝订单码支付模块可实现资金官方直连清算、公钥证书级安全验签、站内原生动态二维码扫码（PC 扫码 + 移动端一键唤起支付宝）以及异步回调加主动查单的双保险零掉单体验。

## What Changes

- 新增支付宝官方直连支付配置与管理能力，原生支持支付宝开放平台强制要求的**公钥证书模式**（`AppID` + `应用私钥` + `应用公钥证书` + `支付宝公钥证书` + `支付宝根证书`，支持管理后台直接选择本地 `.crt` 文件自动读入文本持久化，无需向服务器挂载证书文件），并兼容普通公钥模式与沙箱（Sandbox）测试环境。
- 新增**钱包余额充值（TopUp）**支付宝订单码支付链路：包括人民币应付金额试算、调用 `alipay.trade.precreate` 动态生成订单专属付款二维码、前端站内二维码收银台弹窗（含倒计时、移动端 `alipays://` 唤起按钮、2 秒状态轮询与手动“我已支付”核验）。
- 新增**套餐订阅与 RPM 加购（Subscription）**支付宝订单码支付链路：与现有人民币单价汇率配置统一折算，避免跨币种套利，支持在订阅购买弹窗中直接发起站内支付宝扫码支付。
- 新增支付宝官方**异步通知回调（Webhook）与主动查单（`alipay.trade.query`）双通道结算机制**：严格校验支付宝公钥证书签名、`app_id`、商户单号与实付人民币金额（`total_amount`），通过订单级互斥锁与数据库行锁保障并发回调与查单轮询下的账务幂等安全。
- 接入平台现有的支付合规确认门控（`IsPaymentComplianceConfirmed`）与最小充值额校验。

## Capabilities

### New Capabilities
- `alipay-qrcode-payment`: 支付宝官方订单码支付（`alipay.trade.precreate`）原生直连能力，涵盖凭证与公钥证书配置、合规与可用性门控、钱包充值与套餐订阅动态生码、站内扫码收银台交互、官方异步通知验签及 `alipay.trade.query` 主动查单幂等结算。

### Modified Capabilities
<!-- 当前仓库 openspec/specs/ 下尚无既有主规格文件，本次变更不修改既有已归档 capability spec。 -->

## Impact

- **后端依赖**：基于 Go 标准库（`crypto/x509`、`crypto/rsa`、`crypto/sha256`、`crypto/md5`、`net/http`）原生实现支付宝 OpenAPI 公钥证书加签与验签协议，零新增第三方模块依赖，离线环境可直接构建，不影响 `relaykit/` 模块独立性。
- **后端模块**：
  - `setting/payment_alipay.go`、`model/option.go`、`controller/payment_webhook_availability.go`：支付宝配置项注册、私钥自动脱敏与网关启用状态判定。
  - `service/alipay.go`：支付宝客户端构建（公钥证书文本加载 / 普通公钥加载 / 沙箱切换）、预下单 `TradePreCreate`、异步回调验签 `DecodeNotification` 与主动查单 `TradeQuery`。
  - `controller/topup_alipay.go`、`controller/subscription_payment_alipay.go`、`controller/topup.go`、`router/api-router.go`：充值与订阅下单接口、金额试算接口、状态查询兜底接口与免登录 Webhook 路由。
  - `model/topup.go`、`model/subscription_rpm.go`：新增 `PaymentMethodAlipay` / `PaymentProviderAlipay` 常量，扩展 RPM 回执校验以支持支付宝人民币（`CNY`）订单金额精确核对。
- **前端模块**：
  - `web/src/features/system-settings/integrations/`：支付设置页新增支付宝官方订单码配置分区，支持 `.crt` 证书文件一键导入文本与密钥状态提示。
  - `web/src/features/wallet/`、`web/src/features/subscriptions/`：复用项目已安装的 `qrcode.react` 新增站内支付宝扫码收银台弹窗，打通钱包充值与套餐订阅的扫码、移动端拉起与轮询到账刷新；同步更新全部 7 种前端语言包（`en`, `zh`, `zh-TW`, `fr`, `ja`, `ru`, `vi`）。
