# Tasks

## 1. 后端：倍率设置与读取

- [x] 1.1 在 `setting/operation_setting/` 中新增 `TopupUsdMultiplier` 变量，默认值 `1`，并注册到全局配置管理器，验证 `go build ./setting/...` 通过
- [x] 1.2 在 `model/option.go` 的 `OptionMap` 读写中新增 `TopupUsdMultiplier`，持久化读取与写回，验证设置项能被 `UpdateConfigFromMap` 覆盖并原值返回
- [x] 1.3 新增获取倍率的辅助函数（失败或不合法时回退 `1` 并 `common.SysError` 记录），在所有充值入口复用，验证单元测试通过

## 2. 后端：所有充值通道应用倍率（仅新订单）

- [x] 2.1 `model/topup.go` `Recharge`（Stripe）：入账额度乘以倍率，订单金额字段保持不变，验证单元测试通过
- [x] 2.2 `model/topup.go` `ManualCompleteTopUp`（管理员补单）：入账额度乘以倍率，验证单元测试通过
- [x] 2.3 `model/topup.go` `RechargeCreem`（Creem）：`Amount` 已是产品配置的额度值，按 `Amount * multiplier` 入账（不额外乘 `QuotaPerUnit`），验证单元测试通过
- [x] 2.4 `model/topup.go` `RechargeWaffo`（Waffo）：入账额度乘以倍率，验证单元测试通过
- [x] 2.5 `model/topup.go` `RechargeWaffoPancake`（Waffo Pancake）：入账额度乘以倍率，验证单元测试通过
- [x] 2.6 `controller/topup.go` `EpayNotify`（易支付回调）：入账额度乘以倍率，验证单元测试通过
- [x] 2.7 新增模拟充值测试接口：管理员输入金额，模拟完成一笔充值并入账（金额 × 倍率），不走真实支付渠道，验证单元测试通过
- [x] 2.8 整体编译与现有充值相关测试通过，确认无回归

## 3. 前端：展示实际到账额度与测试按钮

- [x] 3.1 前端读取 `TopupUsdMultiplier` 系统设置（新增类型字段与默认值），验证构建通过
- [x] 3.2 充值确认对话框展示“实际到账：原额度 × 倍率”，验证 UI 文案正确
- [x] 3.3 预设金额卡片展示实际到账额度，验证计算与展示正确
- [x] 3.4 充值页面新增“模拟充值”测试按钮与弹窗：输入金额、点击后调用模拟充值接口，验证 UI 交互正确

## 4. 验证与收尾

- [x] 4.1 运行后端充值相关测试，确认倍率逻辑与历史订单不回溯的行为覆盖
- [x] 4.2 前端 `bun run build` 通过，无类型错误
- [x] 4.3 撰写/补充变更对应的用户侧与管理侧说明文档，并在 `tasks.md` 中标记完成

## Workflow follow-up

- Archive the change after the project's review requirements are satisfied.
- Verify the archived result.
