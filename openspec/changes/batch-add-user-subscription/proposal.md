# Proposal

## Why

管理员目前只能在单个用户的「用户订阅管理」抽屉里逐个添加订阅，给一批用户发同一套餐需要重复操作多次。

## What Changes

- 用户列表勾选用户后，工具栏「查看」按钮左侧出现「批量添加订阅」按钮；未勾选时不显示。
- 点击后弹窗选择订阅套餐，确认后为所选用户一次性添加该套餐。
- 新增管理员接口 `POST /api/subscription/admin/users/subscriptions/batch`，入参 `{ user_ids, plan_id }`，单次最多 100 个用户。
- 全部成功或全部回滚：任一用户失败（如达到购买上限）则整批不添加，并提示失败的用户。
- 保留现有底部批量操作栏（已选数量 / 取消选择）。

## Capabilities

### New Capabilities

- `admin-user-subscription-batch-bind`: 管理员为多个用户批量添加同一订阅套餐。

### Modified Capabilities

（无）

## Impact

- 后端：`router/api-router.go`、`controller/subscription.go`、`model/subscription.go`。
- 前端：`web/src/features/users/`（表格工具栏、新弹窗、api）、i18n 文案。
