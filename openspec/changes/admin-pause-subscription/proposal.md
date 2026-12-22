# Proposal

## Why

模型渠道出故障时，订阅用户的请求会继续消耗订阅额度，管理员需要一种一键停止扣费的方式，并在渠道恢复后恢复订阅。

## What Changes

- 用户订阅新增状态“已暂停”（`paused`），并记录暂停时间。
- 管理员可以暂停和恢复单个用户的某条订阅。
- 管理员可以按套餐暂停和恢复该套餐下所有有效订阅（一键操作）。
- 暂停期间订阅不扣费、不过期、不重置额度；恢复时到期时间和下次重置时间顺延暂停的时长。
- 暂停期间用户的请求始终用钱包余额扣费。
- 用户只能看到“已暂停”状态，不能自行暂停或恢复。

## Capabilities

### New Capabilities

- `admin-subscription-pause`: 管理员暂停和恢复订阅，以及暂停期间的计费行为。

### Modified Capabilities

无。

## Impact

- 后端：`model/subscription.go`（暂停、恢复逻辑）、`controller/subscription.go`、`router/api-router.go`、`controller/audit.go`、`model/user_subscription_labels.go`。
- 前端：套餐管理页、用户订阅弹窗、用户列表的订阅列、七种语言的文案。
- 数据库：`user_subscriptions` 表新增 `paused_at` 列，由 AutoMigrate 添加。
