# Design

## Context

动机见 proposal.md。现状：

- `GetAllUsers` / `SearchUsers` 直接返回 `[]*User`，`User` 无订阅字段。
- 单用户订阅列表走 `AdminListUserSubscriptions` → `GetAllUserSubscriptions`，`SubscriptionSummary` 仅嵌套 `UserSubscription`（有 `plan_id`，无套餐标题/售价）；前端弹窗另拉计划表拼 `title` / `price_amount`。
- 生效判定已有模式：`status = active` 且 `end_time > now`（见 `GetAllActiveUserSubscriptions` / `HasActiveUserSubscription`）。
- 前端用户列在 `web/src/features/users/components/users-columns.tsx`；订阅弹窗仍从行操作进入。

## Goals / Non-Goals

**Goals:**

- 列表/搜索一页用户时批量附带生效订阅摘要（含套餐标题与售价）。
- 前端在分组与角色之间渲染订阅标签列。
- 保持单用户完整订阅管理路径不变。

**Non-Goals:**

- 不改钱包额度列、订阅计费/限流/购买流程。
- 不在列表展示过期/作废订阅，不在列表内做失效/重置/发放。
- 不要求按订阅筛选/排序用户（可后续独立变更）。
- 不强制改 `AdminListUserSubscriptions` 响应形状（弹窗可继续前端拼计划；若顺手复用摘要结构亦可，但非本变更目标）。

## Decisions

1. **在用户列表响应上挂非持久化摘要字段，而不是改表结构。**  
   给列表用的用户 DTO/`User` 增加 `gorm:"-:all"`（或等价）字段，例如 `active_subscriptions`，元素至少含 `plan_id`、`title`、`price_amount`，可选 `subscription_id`、`end_time` 便于调试与后续交互。不落库、不做迁移。  
   **备选**：单独 `GET /api/user/subscriptions/summary?ids=` —— 多一次往返、前端状态更复杂，列表场景收益更低。

2. **分页结果出来后按本页 `user_id` 批量 JOIN 套餐。**  
   在 `GetAllUsers` / `SearchUsers` 拿到当前页用户后，一次查询：`user_subscriptions` JOIN `subscription_plans`，过滤 `user_id IN (...)`、`status = active`、`end_time > now`，按 `end_time desc, id desc` 排序，再按用户分组填回。避免每用户一次查询。套餐缺失时跳过或标题回退为 `#plan_id`，不得拖垮整页。  
   **备选**：对每个用户调 `GetAllActiveUserSubscriptions` 再查 plan —— 明确 N+1，拒绝。

3. **价格取当前套餐 `price_amount`，不快照历史成交价。**  
   列表标签语义是「关联的套餐标价」，与订阅管理页套餐价一致；订单成交价不在本列展示。管理员改价后列表立即反映当前套餐价。

4. **前端新增订阅列，复用现有 Badge/StatusBadge 风格。**  
   列插在 `group` 与 `role` 之间；标签文案形如 `Title $x.xx`（货币格式与订阅管理页价格列一致，现为 `$` + 两位小数）；空状态用 i18n「无订阅」。类型扩展 `userSchema`；点击标签可选打开已有 `UserSubscriptionsDialog`，但不是硬性要求——至少保留行操作入口。

5. **测试落在批量摘要与列表契约。**  
   后端表测：多用户混合（多生效 / 仅过期 / 无订阅）、分页只附本页用户、售价与标题来自 plan。前端：列渲染多标签与空状态（行为级，不测实现细节）。

## Risks / Trade-offs

- [一页用户订阅很多导致单元格拥挤] → 仅生效订阅；CSS 换行；后续可加「+N」折叠，本变更不做。
- [JOIN 在大页放大查询] → 仅本页 user_id；有索引 `idx_user_sub_active`；保持现有 page_size。
- [套餐改价后列表价与购买时不一致] → 明确展示当前套餐标价；成交价仍在订单/弹窗侧。
- [把字段挂在 `User` 上可能被其他序列化路径带出] → 字段 omitempty + 仅列表装配；单用户 `GetUser` 可不填。

## Migration Plan

无 schema 迁移。先部署后端（旧前端忽略未知字段），再部署前端。回滚前端即可隐藏列；回滚后端则字段消失，前端应把缺失摘要当空集合处理。
