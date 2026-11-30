# Design

## Context

See proposal.md for motivation. Current state:

- `QuotaPerUnit` (常量，当前 500,000) 把美元换成系统额度单位，倍率固定为 1，无运营可调项。
- 充值入账分散在 `model/topup.go` 的多个函数（`Recharge`、`ManualCompleteTopUp`、`RechargeCreem`、`RechargeWaffo`、`RechargeWaffoPancake`）和 `controller/topup.go` 的 `EpayNotify` 中。
- 系统设置已有 `QuotaPerUnit`、`USDExchangeRate` 等可运营配置项，遵循 `setting/operation_setting/` + `model/option.go` 的读写模式。

## Goals / Non-Goals

**Goals:**
- 新增 `TopupUsdMultiplier` 系统设置，默认 1，后台可调。
- 所有新订单的入账额度统一乘以该倍率；支付金额与订单记录保持美元不变。
- 历史订单不回溯，仅新订单生效。

**Non-Goals:**
- 不改变支付渠道、支付金额计算逻辑。
- 不改变已完成订单的已入账额度。
- 不引入新的货币种类或汇率体系。
- 测试按钮不调用真实支付渠道，不产生真实订单支付记录，仅模拟入账。

## Decisions

### 决定 1：新增独立设置项 `TopupUsdMultiplier`，默认 1

理由：与 `QuotaPerUnit` 分离，避免修改底层常量；默认 1 保证现有部署零影响。备选方案是把 7 直接写死在充值逻辑中，但会丧失运营灵活性，且违反“可配置”的需求。

### 决定 2：在每个充值入口的 `quotaToAdd` 计算后乘以倍率

理由：入口少且集中（5 个函数），比在 `User` 增额统一拦截更精确，避免把非充值额度变动（如邀请奖励、余额转移）误乘。每个入口共享同一个读取倍率的辅助函数，减少重复。

### 决定 3：倍率读取失败或不合法时回退默认值 1，并通过 `common.SysError` 记录

理由：充值是财务相关路径，配置缺失不应导致订单失败；宁可按 1 入账，避免用户支付后不计额度。

## Risks / Trade-offs

- [财务差异风险] 用户支付 $10，后台看到订单金额 $10，但余额增加相当于 $70 的额度，对账时需解释倍率关系。 → Mitigation：充值记录日志与订单字段保留原始金额，仅额度入账乘倍率；前端确认页展示实际到账额度。
- [并发配置变更风险] 订单处理中途修改倍率，可能导致同一订单按不同倍率计算。 → Mitigation：倍率在事务内读取并固定用于该订单，与订单状态变更原子化。
- [Creem 特殊性] `RechargeCreem` 当前使用 `topUp.Amount` 直接作为额度（未乘 `QuotaPerUnit`），需先对齐到美元→额度再乘倍率。 → Mitigation：在设计阶段已标记，实现时统一按 `Amount * QuotaPerUnit * multiplier` 处理。

## Migration Plan

1. 后台新增 `TopupUsdMultiplier` 设置项，默认值 `1`。
2. 现有部署升级后行为不变（倍率为 1）。
3. 运营如需 1:7，在后台将倍率设为 7；此后新订单按 1:7 入账。
4. 回滚：将倍率改回 1，或移除设置项，系统回退默认值 1。
