# Design

## Context

动机见 proposal.md。现状：

- 用户列表排序是服务端的：`sort_by` / `sort_order` → `UserSortOptions.Apply`，白名单 `userSortColumns` 映到 `users` 表列；非 `id` 时追加 `id DESC` 稳定键。
- 订阅列已由 `show-user-subscription-labels` 落地：摘要在分页**之后** `FillUsersActiveSubscriptions`；列 `id: 'subscriptions'` 且 `enableSorting: false`；前端 `USER_SORTABLE_COLUMNS` / `UserSortBy` 未包含订阅。
- 生效判定与代表订阅约定：`status = active` 且 `end_time > now`；摘要内按 `end_time desc, id desc`（代表 = 第一条）。

## Goals / Non-Goals

**Goals:**

- 订阅列可服务端排序；复合键：有无 → 代表套餐价 → 代表到期时间 → `users.id`。
- 列表与搜索共用同一排序实现。
- 升/降序翻转复合键方向，行为可测。

**Non-Goals:**

- 不做「到期优先」与「价格优先」两套互相切换的独立 UI 模式（到期作为同价次级键即可满足「远近」；独立模式可后续加 `sort_by`）。
- 不改标签展示、不按套餐名排序、不做本页前端排序。
- 不引入 schema 迁移或物化排序列。

## Decisions

1. **新增 `sort_by=subscription`，列 id 与 API 对齐为 `subscription`。**  
   前端列从 `subscriptions` 改为 `subscription`（或保留展示 id 但 sort id 用 `subscription`——优先让 TanStack 列 `id` = `subscription`，避免映射层）。加入 `UserSortBy` 与 `USER_SORTABLE_COLUMNS`，去掉 `enableSorting: false`。  
   **备选**：`subscriptions` 复数 —— 与现有单数字段风格不一致，拒绝。

2. **在分页查询的 ORDER BY 使用标量子查询 / LEFT JOIN 聚合，而不是先填摘要再排。**  
   排序发生在 `Find` 之前；摘要填充仍在之后。为每个用户计算：
   - `has_active`：是否存在生效订阅（0/1）
   - `rep_price`：代表订阅对应 `subscription_plans.price_amount`（无则 NULL/0，与无订阅同一侧）
   - `rep_end`：代表订阅 `end_time`  
   代表订阅选取 SQL 必须与摘要一致（`end_time DESC, id DESC` 的第一条）。跨 SQLite/MySQL/PostgreSQL 可用「相关子查询」或「派生表按 user_id 聚合」；避免依赖仅某一方言的 `DISTINCT ON`。若用 JOIN 聚合，注意不要放大行数破坏 `Count`。  
   **备选**：查全表到内存排序 —— 用户量大时不可接受。

3. **降序语义固定为：has DESC, price DESC, end_time DESC, id DESC；升序全部取反。**  
   与产品确认的「有无优先、高的优先、到期远近」一致。`UserSortOptions.Apply` 对 `subscription` 走专用分支，不再走简单列名映射；`userSortColumns` 可登记占位或并行专用集合。非法 `sort_by` 仍回退 `id desc`。

4. **测试覆盖复合键与分页。**  
   表测构造：无订阅 / 低价 / 高价 / 同价不同到期；断言 `GetAllUsers` / `SearchUsers` 在 `subscription` asc/desc 下的 id 次序；确认排序不依赖 `FillUsersActiveSubscriptions` 的调用顺序错误。

## Risks / Trade-offs

- [子查询在大用户表上变慢] → 依赖已有 `idx_user_sub_active`；仅排序路径计算；必要时后续物化，本变更不做。
- [代表订阅 SQL 与摘要填充漂移] → 共用选取规则文档化，并加回归测锁定期限/id 次序。
- [COALESCE 把无订阅价当成 0 与真 0 元套餐混淆] → 主序用 has_active 分开；0 元套餐仍属「有订阅」。
- [改列 id 影响 URL/本地排序状态] → 新列此前不可排序，无历史 sort 状态；可接受。

## Migration Plan

无 DB 迁移。先部署后端（识别 `sort_by=subscription`），再部署前端打开排序。旧前端不传该 sort_by 则行为不变。回滚前端即可去掉排序入口；回滚后端后未知 sort_by 回退 id。
