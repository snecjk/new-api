# Proposal

## Why

当前充值按 `1 美元 = QuotaPerUnit` 的固定比例入账，且 `QuotaPerUnit` 为只读常量，没有运营侧可调的倍率。用户希望充值后的金额可以按可配置倍率转换（例如充值 10 美元，实际获得 70 美元额度），以便运营灵活调整充值赠送力度，同时支付金额和订单记录保持美元不变。

## What Changes

- 新增可配置的充值 USD 倍率设置（`TopupUsdMultiplier`，默认 `1`，保持现有行为），由后台管理员设置并持久化。
- 所有充值通道（Stripe、易支付、Creem、Waffo、Waffo Pancake、管理员补单）的入账额度统一乘以该倍率，支付金额本身不变。
- 倍率仅对新订单生效；已完成或待支付的历史订单不补用、不回溯。
- 前端展示层可读取该倍率，用于充值确认页与预设金额卡片显示实际到账额度。
- 新增模拟充值（测试按钮）：管理员可在前端点击按钮，按指定金额模拟一笔充值并完成入账，不走真实支付渠道，入账额度同样乘以倍率，用于验证倍率逻辑。

## Capabilities

### New Capabilities

- `topup-multiplier`: 充值额度倍率能力，覆盖充值入账额度的倍率配置、持久化以及在所有充值通道中的应用。

### Modified Capabilities

- 无（项目中暂无相关充值倍率能力的现有 spec，无需修改既定 spec）。

## Impact

- 后端：`model/topup.go` 中的 `Recharge`、`ManualCompleteTopUp`、`RechargeCreem`、`RechargeWaffo`、`RechargeWaffoPancake`；`controller/topup.go` 中的 `EpayNotify`；新增模拟充值测试接口与入口。
- 设置系统：`setting/operation_setting/` 新增倍率配置项；`model/option.go` 新增 OptionMap 读写。
- 前端：充值确认页与预设金额卡片可能需展示实际到账额度；系统设置页可能新增倍率编辑项；充值页面新增“模拟充值”测试按钮及弹窗。
