# Proposal

## Why
现有 wxpay 依赖易支付。已有微信商户号的运营方需要直接结算，用户需要像支付宝一样在站内扫码完成三类购买。

## What Changes
- 新增默认关闭的微信支付 API v3 直连 Native 通道，支持钱包充值、套餐订阅、RPM 加购。
- 提供商户开通清单、凭据配置、人民币报价、二维码、本人查单、通知和补偿结算。
- 保留支付宝与易支付；不做 JSAPI、H5、自动续费、退款或分账。

## Capabilities
### New Capabilities
- `wechatpay-native`: 微信扫码收款、核验和一次性交付。

### Modified Capabilities

## Impact
涉及 Go 支付设置、路由、控制器、微信官方 SDK、订单及返佣事务、数据库迁移和 React 设置及收银台。需商户开通权限及公网 HTTPS 通知地址。
