# Design

## Context
沿用 controller/topup_alipay.go 的交互与订单分流，复用 TopUp、SubscriptionOrder 及其 RPM 用途。微信登录配置与支付无关。

## Goals / Non-Goals
**Goals:** 三个场景同时上线，用户关闭页面后仍能结算。
**Non-Goals:** 不做移动端同机拉起、服务商模式、自动退款或全站支付重构。

## Decisions

### 商户准备及上线
1. 在[微信支付商户平台](https://pay.weixin.qq.com/)按真实经营主体申请普通商户，准备执照、负责人身份、结算账户、网站及服务说明。先确认 AI API 服务、预付额度和订阅的类目准入及网站资质，具体材料和费率以平台审核签约为准。
2. 完成验证签约，确认 Native 产品权限和 AppID 与商户号绑定。配置公网 HTTPS 回调，验证反代不改写原始请求体和签名头。
3. 准备商户证书序列号及配套私钥、32 字节 APIv3 密钥、微信支付公钥及公钥 ID。首版只支持公钥模式。setting/payment_wechatpay.go 和 Option 管理开关、AppID、商户号、公钥信息、单价与门槛；私钥和 APIv3 密钥用部署 Secret 注入，后台只显示是否就绪。未完成配置或合规确认禁止新单。
4. 小额验证三种订单及商户账单后开放。回滚时停新单，保留旧凭据、回调与查单直到存量清零，再撤配置。

### 接口和计价
router/api-router.go 注册以下路径，controller/topup_wechatpay.go 和 subscription_payment_wechatpay.go 负责鉴权与校验。provider=wechatpay，method=wechat_qrcode，不重用 wxpay。
- POST /api/user/wechatpay/amount、/api/user/wechatpay/pay：同一报价函数，按支付宝规则先归一化 Tokens，再乘分组倍率、档位折扣和人民币单价。单价未覆盖则取全局 Price，无有效价格拒绝。
- POST /api/subscription/wechatpay/pay：复用套餐限购、订阅归属、状态和档位校验；套餐或 RPM 基础价只乘单价。model/subscription_rpm.go 为微信校验 CNY。
- 下单限流。decimal 四舍五入到分，检查正数及上界再转整数。先落 pending，再请求 Native；返回 trade_no、code_url、total_fen、expires_at。单号 WXW 或 WXS 加 26 位随机编码，唯一冲突重试。新增微信支付记录，以商户单号唯一关联业务单，保存用途、商户、AppID、应收分、到期时间、核验状态及唯一可空微信交易号，避免浮点反算。三库增量建表，不改老单。
- GET /api/user/wechatpay/status?trade_no=...：三场景共用，先核归属，再读本地，待支付单按单限频查微信。
- POST /api/wechatpay/notify：匿名限体积，使用[官方 Go SDK](https://github.com/wechatpay-apiv3/wechatpay-go)处理签名、验签和解密，避免自写协议。service/wechatpay.go 封装 Native 下单、查单、关单与通知解析。

### 结算和交互
通知仅处理 TRANSACTION.SUCCESS，和查单共用核验器。核对 SUCCESS、商户与应用、订单与渠道、交易号及 CNY amount.total（非优惠后 payer_total）。网络调用在事务外。事务内 lockForUpdate(tx) 和 pending 条件更新检查影响行数，避免依赖进程锁。钱包复用 TopupQuotaFromUSD 和 grantAffTopupCommission；订阅提取现有 CompleteSubscriptionOrder 的事务内逻辑，重验限购和 RPM 目标。支付记录与权益同事务提交，提交后刷新缓存、记日志，返回 204；一致重复通知同样应答，临时失败回滚返回 5xx。不可交付的已付款单单独持久化待人工处理并告警，禁止盲目补单。

前端复用支付宝弹窗的二维码、倒计时和轮询逻辑，保留支付宝专属拉起按钮。微信只展示扫码提示，建议有效期 15 分钟，每 3 秒查本地，关闭即停；成功刷新钱包、历史或订阅及 RPM。

## Risks / Trade-offs
- 下单超时不换号重试；后台分批退避查待确认单。到期先查，未付则关单，关单冲突再查；仅确认已关闭才过期。已付迟到通知正常核验，矛盾结果转人工。
- 公钥模式降低证书维护成本，但上线前须验证商户支持及 SDK 版本；轮换期间保留旧验签材料。不得记录密钥、完整回调或二维码。
