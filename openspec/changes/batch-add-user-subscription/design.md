# Design

## Context

单用户添加走 `model.AdminBindSubscription`：每个用户一个事务，调用 `CreateUserSubscriptionFromPlanTx`（含 `MaxPurchasePerUser` 校验、套餐 `UpgradeGroup` 分组升级），提交后刷新分组缓存。用户表为服务端分页且行选择以页内索引为键，只能选当前页。

## Goals / Non-Goals

**Goals:** 复用单用户创建逻辑，实现整批原子添加。

**Non-Goals:** 跨页 / 全量筛选结果选择；批量删除或重置订阅；修改共享 DataTable 组件。

## Decisions

- **新增批量接口而非前端循环调用**：一次请求即可保证原子性与统一校验；前端循环无法回滚。
- **单一事务**：新增 `model.AdminBatchBindSubscription(userIds, planId)`，在一个 `DB.Transaction` 中逐个调用 `CreateUserSubscriptionFromPlanTx`，出错即返回 `用户 %d: %v` 触发整体回滚。分组变化的用户在提交**后**统一 `refreshSubscriptionUserGroupCache`。
- **校验放在 controller**：`plan_id > 0`；`user_ids` 去重后 1..100 且均 > 0；沿用 `requirePaymentCompliance`。上限常量 `maxBatchBindUsers = 100`。
- **审计**：成功后记录一条 `recordManageAuditFor`（plan_id、user_ids、数量）。
- **前端按钮**：通过 `toolbarProps.preActions` 传入，按 `table.getSelectedRowModel().rows.length > 0` 条件渲染，位置即「查看」左侧。套餐下拉复用现有用户订阅抽屉的套餐列表接口。成功后 `table.resetRowSelection()` 并 invalidate 用户列表查询。

## Risks / Trade-offs

- [100 个用户的单事务锁持有时间较长] → 上限 100，且每用户仅少量读写。
- [一人失败整批失败] → 错误信息带用户 ID，管理员取消勾选后重试。
