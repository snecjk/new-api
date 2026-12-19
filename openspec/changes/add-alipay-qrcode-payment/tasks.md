# Tasks

## 1. 依赖、配置存储与可用性门控

- [ ] 1.1 在根 Go 模块引入 `github.com/smartwalle/alipay/v3`，并在 `model/topup.go` 新增 `PaymentMethodAlipay = "alipay_qrcode"` 与 `PaymentProviderAlipay = "alipay"` 常量；运行 `go mod tidy && go build ./model/...` 验证编译通过。
- [ ] 1.2 新建 `setting/payment_alipay.go` 并在 `model/option.go`、`controller/option.go` 中注册支付宝配置项（`AlipayEnabled`、`AlipaySandbox`、`AlipaySignMode`、`AlipayAppId`、`AlipayPrivateKey`、`AlipayAppCert`、`AlipayPublicCert`、`AlipayRootCert`、`AlipayPublicKey`、`AlipayUnitPrice`、`AlipayMinTopUp`）及只读状态标记（`AlipayPrivateKeyConfigured`、`AlipayPublicKeyConfigured`），确保私钥字段在 `GetOptions` 中不回显明文；编写单元测试并运行 `go test ./controller -run TestAlipayOption` 验证脱敏与配置读写。
- [ ] 1.3 在 `controller/payment_webhook_availability.go` 实现 `isAlipayTopUpEnabled()`、`isAlipayWebhookConfigured()` 与 `isAlipayWebhookEnabled()`（校验合规确认门控、开关、公钥证书模式三张证书或普通公钥模式密钥完整性），并在 `controller/payment_webhook_availability_test.go` 补充表格驱动测试；运行 `go test ./controller -run TestAlipay` 验证所有门控分支通过。

## 2. 支付宝网关服务层与双通道幂等结算

- [ ] 2.1 新建 `service/alipay.go`，实现带配置指纹热更新缓存的支付宝客户端构建（支持从配置文本直接加载公钥证书 `LoadAppCertPublicKey` / `LoadAliPayRootCert` / `LoadAliPayPublicKey`、普通公钥模式及沙箱切换），封装 `AlipayPreCreate`（动态上送 `notify_url` 与 `timeout_express=15m`）、`AlipayVerifyNotification` 与 `AlipayQueryTrade`；编写自签名测试证书单元测试并运行 `go test ./service -run TestAlipay` 验证证书序列号加载与客户端热重建。
- [ ] 2.2 在 `model/subscription_rpm.go` 扩展 `ValidateSubscriptionRPMReceipt` 支持人民币（`"CNY"`）订单金额与 `order.Money` 的精确两位小数校验，并在 `model/subscription_rpm_test.go` 补充测试用例；运行 `go test ./model -run TestSubscriptionRPM` 验证既有 USD 与新增 CNY 回执校验均通过。
- [ ] 2.3 新建 `controller/topup_alipay.go` 与 `controller/subscription_payment_alipay.go`，实现钱包充值试算 `RequestAlipayAmount`、充值预下单 `RequestAlipayPay`、套餐/RPM 订阅预下单 `SubscriptionRequestAlipayPay`、统一异步回调 `AlipayNotify`（校验签名、`app_id`、`total_amount` 与 `PaymentProviderAlipay`）以及带本人鉴权与 3 秒节流的订单状态查询+主动查单兜底接口 `GetAlipayOrderStatus`；同步更新 `controller/topup.go` 的 `GetTopUpInfo`（暴露 `enable_alipay_topup`、`alipay_min_topup`、`alipay_unit_price` 与 `alipay_qrcode` 支付项）及 `router/api-router.go` 路由注册，编写覆盖下单校验、防金额篡改、越权查单拦截与并发幂等结算的控制器测试并运行 `go test ./controller -run TestAlipay` 验证通过。

## 3. 前端管理后台配置与站内扫码收银台

- [ ] 3.1 在 `web/src/features/system-settings/integrations/` 新增支付宝官方订单码配置区块并接入 `payment-settings-section.tsx`，支持启用开关、沙箱开关、公钥证书/普通公钥模式切换、`AppID`、私钥已配置状态提示以及 `.crt` 证书文件本地一键读取填入文本；运行 `cd web && bun run typecheck` 验证表单类型与 schema 校验无误。
- [ ] 3.2 在 `web/src/features/wallet/` 与 `web/src/features/subscriptions/` 中接入 `alipay_qrcode` 支付类型、金额试算与下单 API，基于现成 `qrcode.react` 新增共用的站内支付宝扫码收银台弹窗组件（展示动态二维码、精确人民币金额、有效倒计时、移动端 `alipays://` 一键拉起按钮、2.5 秒状态轮询与手动“我已支付”核验，支付成功后自动关闭并刷新用户额度/订阅列表），并在 `web/src/features/wallet/lib/payment.test.ts` 与 `use-payment.test.ts` 补充支付宝分发单测；运行 `cd web && bun test && bun run typecheck` 验证通过。
- [ ] 3.3 按照 `i18n-translate` 规范将所有新增前端 UI 文案补齐到 `web/src/i18n/locales/` 全部 7 个语言文件（`en.json`、`zh.json`、`zh-TW.json`、`fr.json`、`ja.json`、`ru.json`、`vi.json`），运行 `cd web && bun run i18n:sync` 验证无缺失或未翻译键。

## 4. 全栈集成校验

- [ ] 4.1 运行后端全量编译与相关测试 `go build ./... && go test ./controller/... ./service/... ./model/...` 以及前端生产构建检查 `cd web && bun run build:check && bun run lint`，验证前后端零编译错误、零 lint 报错且所有测试绿灯。

## Workflow follow-up

- 待所有实现任务与代码审查验证完成后，归档 `add-alipay-qrcode-payment` 变更并将能力规格同步至主规格目录。
