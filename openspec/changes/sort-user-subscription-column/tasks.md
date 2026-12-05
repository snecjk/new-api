# Tasks

## 1. Backend subscription sort

- [x] 1.1 扩展用户排序白名单与 `UserSortOptions.Apply`：支持 `sort_by=subscription`，按 has_active → rep_price → rep_end → id 复合排序（升/降序整体反向）；验证非法 sort_by 仍回退 id，且 SQLite 下表测覆盖有无/价格/同价到期次序
- [x] 1.2 代表订阅选取与 `FillUsersActiveSubscriptions` 规则对齐（生效 + `end_time desc, id desc`）；验证排序不依赖摘要填充，且 `GetAllUsers` / `SearchUsers` 在 subscription 排序下分页切片正确

## 2. Frontend column wiring

- [x] 2.1 将订阅列排序 id 对齐为 `subscription`，加入 `UserSortBy` 与 `USER_SORTABLE_COLUMNS`，启用表头排序；验证点击表头会带上 `sort_by=subscription` 与 `sort_order`
- [x] 2.2 补充必要的前端或契约级回归（列可排序 / 参数传递）；验证受影响文件 typecheck 与 lint 通过

## 3. Integration check

- [x] 3.1 本地验证：降序时有订阅且高价靠前、无订阅靠后；同价时到期更晚靠前；升序反向；`openspec validate sort-user-subscription-column` 通过

## Workflow follow-up

- 实现与评审通过后归档本 change；与 `show-user-subscription-labels` 一并或先后归档时合并进 `admin-user-subscription-labels` 主 spec。
