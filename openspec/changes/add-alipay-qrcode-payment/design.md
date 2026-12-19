# Design

## Context

`new-api` 目前采用平行网关架构承载支付通道（易支付 `topup.go`、Stripe `topup_stripe.go`、Creem `topup_creem.go`、Waffo `topup_waffo.go`、Waffo Pancake `topup_waffo_pancake.go`），所有充值订单统一落库 `model.TopUp`，套餐与 RPM 加购订单落库 `model.SubscriptionOrder`，并统一受 `operation_setting.IsPaymentComplianceConfirmed()` 合规门控约束（背景动机见 `proposal.md`）。

支付宝开放平台近期将动态二维码主扫能力收敛至**「订单码支付」（`alipay.trade.precreate`）**，且强制要求自研应用使用**公钥证书模式**（请求需携带应用公钥证书序列号 `app_cert_sn` 与支付宝根证书序列号 `alipay_root_cert_sn`，响应与回调需用支付宝公钥证书验签）。同时，前端工作区 `web/package.json` 已内置 `qrcode.react`（`^4.2.0`），可直接渲染站内扫码收银台而无需新增前端第三方包。

## Goals / Non-Goals

**Goals:**
- 以独立平行通道（`PaymentProviderAlipay = "alipay"`、`PaymentMethodAlipay = "alipay_qrcode"`）接入支付宝订单码支付，不侵入、不破坏现有的易支付（`type: "alipay"`）配置与兼容层。
- 全部证书与密钥通过数据库 `Option` 文本持久化管理，零外部磁盘文件依赖，适应单二进制与 Docker 容器化无状态部署。
- 统一钱包充值（TopUp）与套餐订阅/RPM 加购（Subscription）的人民币汇率折算规则与单 Webhook 路由分发。
- 实现“官方 Webhook 异步验签 + 节流式 `alipay.trade.query` 主动查单兜底 + 订单互斥锁/行锁幂等结算”闭环。

**Non-Goals:**
- 本次不引入支付宝电脑网站跳转支付（`alipay.trade.page.pay`）或商家扫码枪被扫支付（`alipay.trade.pay`）。
- 本次不实现站内自助原路退款接口（管理员如需退款可直接在支付宝商家中心操作，与现有 EPay / Stripe 行为一致）。
- 不修改 `relaykit/` 独立子模块。

## Decisions

### 1. 协议实现与证书内存加载：Go 标准库原生实现（零外部 SDK 依赖）
- **选择**：在 `service/alipay.go` 中基于 Go 标准库 `crypto/x509`、`crypto/rsa`、`crypto/sha256`、`crypto/md5` 与 `net/http` 原生实现支付宝 OpenAPI（`gateway.do`）公钥证书与普通公钥协议。
- **理由**：支付宝 `gateway.do` 协议本身仅涉及 PKCS1/PKCS8 私钥 RSA2（SHA-256）签名、X.509 证书 `md5(issuerDN + serialNumber)` 序列号提取（根证书筛选 `SHA1WithRSA` / `SHA256WithRSA` 并以 `_` 拼接）以及原始响应节点验签。使用标准库原生实现不仅支持直接从数据库 PEM 文本内存加载证书而无需落盘 `.crt` 文件，还能保持 `go.mod` 零膨胀，在离线构建环境中 100% 稳定编译。
- **备选方案对比**：
  - 外部 SDK（`smartwalle/alipay/v3` / `go-pay/gopay`）：需依赖外部 Go Module Proxy 拉取第三方包，在受限或离线构建环境中存在拉包阻塞，且我们所需的接口面仅限于 `alipay.trade.precreate`、`alipay.trade.query` 与异步通知验签三个方法。

### 2. 配置存储、私钥脱敏与前端 `.crt` 免上传读取
- **配置项设计**（`setting/payment_alipay.go` + `model/option.go`）：
  - `AlipayEnabled` (`bool`)：总开关
  - `AlipaySandbox` (`bool`)：沙箱环境开关（默认 `false`，指向 `https://openapi.alipay.com/gateway.do`）
  - `AlipaySignMode` (`string`)：`"cert"`（默认，公钥证书模式）或 `"key"`（兼容普通公钥模式）
  - `AlipayAppId` (`string`)：支付宝应用 `AppID`
  - `AlipayPrivateKey` (`string`)：应用私钥（PKCS8/PKCS1 Base64 或 PEM，因以 `Key` 结尾，`controller/option.go` 的 `GetOptions` 自动过滤不向前端泄露明文）
  - `AlipayAppCert` (`string`)：`appCertPublicKey_*.crt` PEM 文本
  - `AlipayPublicCert` (`string`)：`alipayCertPublicKey_RSA2.crt` PEM 文本
  - `AlipayRootCert` (`string`)：`alipayRootCert.crt` PEM 文本
  - `AlipayPublicKey` (`string`)：普通公钥模式下的支付宝公钥（以 `Key` 结尾自动脱敏）
  - `AlipayUnitPrice` (`float64`)：每单位充值额度对应的人民币单价（默认 `0`，为 `0` 或负数时自动回退取 `operation_setting.Price`，保持与全局人民币价格一致；也可独立覆盖）
  - `AlipayMinTopUp` (`int`)：最小充值数量（默认 `1`）
- **私钥已配置状态感知**：为避免管理员打开设置页时不知道 `AlipayPrivateKey` 是否已保存，在 `GetOptions`（或专用只读派生键 `AlipayPrivateKeyConfigured` / `AlipayPublicKeyConfigured`）返回 `"true"/"false"` 布尔标记；前端仅在管理员实际输入新私钥时才提交 `PUT /api/option/` 更新 `AlipayPrivateKey`。
- **前端 `.crt` 一键读取**：管理后台每个证书字段同时提供多行文本框与 `<input type="file" accept=".crt,.pem" />` 本地文件读取按钮，利用浏览器 `File.text()` 直接填入 PEM 文本并走现有 `useUpdateOption` 保存。

### 3. 汇率折算与跨场景防套利统一计价
- **有效单价函数** `effectiveAlipayUnitPrice()`：若 `setting.AlipayUnitPrice > 0` 则使用 `setting.AlipayUnitPrice`，否则使用 `operation_setting.Price`（若仍 `<= 0` 则兜底 `1.0`）。
- **钱包余额充值（TopUp）**：
  - 与 `getPayMoney` / `getWaffoPancakePayMoney` 保持一致：`Tokens` 展示模式下先除以 `QuotaPerUnit` 归一化为基础额度单位，再乘 `effectiveAlipayUnitPrice() * topupGroupRatio * discount`，使用 `shopspring/decimal` 四舍五入保留 2 位小数（人民币分，`Round(2)`），记入 `TopUp.Money`。
- **套餐订阅与 RPM 加购（Subscription）**：
  - 系统中 `SubscriptionPlan.PriceAmount` 与 `SubscriptionRPMTier.PriceAmount` 均以基础 USD 单位定价（余额购买时按 `PriceAmount * QuotaPerUnit` 扣费）。
  - 因此支付宝发起订阅或 RPM 加购时，应付人民币金额统一按 `decimal.NewFromFloat(basePrice).Mul(decimal.NewFromFloat(effectiveAlipayUnitPrice())).Round(2)` 计算，并写入 `SubscriptionOrder.Money`！这样当站点 `Price = 7.3` 时，`$10` 套餐在支付宝收 `¥73.00`；当站点为 `1:1` 人民币定价（`Price = 1`）时收 `¥10.00`，彻底消除跨币种套利。
  - 同步调整 `model.ValidateSubscriptionRPMReceipt`：允许人民币渠道传入 `"CNY"` 并精确校验支付宝实付金额 `paid.Equal(decimal.NewFromFloat(order.Money).Round(2))`（不影响既有 Stripe/EPay/Creem 的 `"USD"` 校验逻辑）。

### 4. 路由规划、单号前缀分发与双保险幂等结算

```text
  [ 前端钱包页 / 订阅购买弹窗 ]
        |
        | 1. POST /api/user/alipay/pay  或  POST /api/subscription/alipay/pay
        v
  [ service.AlipayPreCreate ] ---> 支付宝网关 alipay.trade.precreate (timeout_express=15m)
        |                          返回 qr_code (https://qr.alipay.com/bax...)
        v
  [ 站内 AlipayQrDialog (qrcode.react) ]
        |--- PC 端展示二维码 + 应付人民币 ¥XX.XX + 15分钟倒计时
        |--- 移动端展示 "打开支付宝付款" (alipays://platformapi/startapp?saId=10000007&qrcode=...)
        |
        +---> [通道 A: 支付宝官方异步通知] POST /api/alipay/notify (免鉴权, 证书验签)
        |
        +---> [通道 B: 前端每 2.5s 轮询]   GET /api/user/alipay/status?trade_no=... (UserAuth)
                    |
                    +--> 本地仍为 pending 且距上次远程查单 >= 3s 时，调 alipay.trade.query 兜底
                    v
              [ service/controller 统一结算器 settleAlipayOrder(tradeNo, totalAmount, buyerId, rawPayload) ]
                    |
                    +--> LockOrder(tradeNo) + 数据库事务 lockForUpdate(tx)
                    +--> 校验 app_id / PaymentProvider == "alipay" / total_amount == order.Money
                    +--> ALIPAY_SUB_ 前缀 -> CompleteSubscriptionOrder
                    +--> ALIPAY_TOPUP_ 前缀 -> 更新 TopUp 状态并发放 TopupQuotaFromUSD 额度
```

- **单号编码规范**：
  - 钱包充值：`ALIPAY_TOPUP_<userId>_<unixMilli>_<rand6>`（总长 `< 40` 字符，远低于支付宝 `out_trade_no` 64 字符上限）。
  - 套餐/RPM 订阅：`ALIPAY_SUB_<userId>_<unixMilli>_<rand6>`。
  - 单一异步回调地址 `POST /api/alipay/notify`（拼接在 `service.GetCallbackAddress()` 后作为 `notify_url` 随每次 `TradePreCreate` 动态上送，管理员无需在支付宝开放平台手填固定应用网关）直接通过 `ALIPAY_SUB_` 前缀或查表精准路由到订阅或充值结算。
- **主动查单节流保护**：在内存 `sync.Map` 记录每个 `trade_no` 最近一次调用远程 `alipay.trade.query` 的时间戳（最小间隔 3 秒，用户手动点“我已支付，立即刷新”时可传 `force=1` 放宽至 1 秒），避免前端高频轮询打满支付宝 OpenAPI 限流配额；同时仅允许 `order.UserId == currentUserId` 的本人查询，杜绝越权枚举。

## Risks / Trade-offs

- **[Risk] 证书更新后内存客户端缓存过期** -> **Mitigation**：在 `service/alipay.go` 中对当前生效的 `(AppId, SignMode, Sandbox, PrivateKey, Certs)` 计算 SHA-256 指纹缓存 `*alipay.Client`，管理员在后台修改任一证书或密钥后，下一次请求因指纹变化自动热重建客户端，无需重启 `new-api` 进程。
- **[Risk] 反向代理/CDN 拦截支付宝回调或公网不可达** -> **Mitigation**：已内置前端轮询触发后端 `alipay.trade.query` 主动查单结算链路，即使服务器完全无公网入站（例如本地开发调试或防火墙拦截），用户扫码付完 2~3 秒内依然能通过主动查单自动完成入账。
- **[Risk] 管理员未启用易支付（EPay）但 `operation_setting.PayMethods` 默认残留旧 `alipay` 项造成前端出现两个“支付宝”按钮** -> **Mitigation**：原生通道使用独立 `type: "alipay_qrcode"`（在 `GetTopUpInfo` 中自动注入），同时检查现有 `GetTopUpInfo` 对 `PayMethods` 的返回逻辑：当 `!isEpayTopUpEnabled()` 时，过滤掉仅属于未配置 EPay 的默认占位支付方式（保留已启用的独立网关 `stripe` / `waffo_pancake` / `waffo` / `alipay_qrcode`），并确保现有单元测试与前端支付路由 `isAlipayQrPayment` 清晰隔离。
- **[Risk] 跨数据库行锁兼容性** -> **Mitigation**：充值与订阅完成事务严格复用 `model/` 现有的 `lockForUpdate(tx)` 辅助函数及订单级 `LockOrder(tradeNo)`，同时兼容 SQLite、MySQL 与 PostgreSQL。
