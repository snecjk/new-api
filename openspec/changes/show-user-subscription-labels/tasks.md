# Tasks

## 1. Backend subscription summary for user lists

- [x] 1.1 定义列表用生效订阅摘要结构，并在 `User`（或列表 DTO）上增加非持久化 `active_subscriptions` 字段（`gorm:"-:all"` + `omitempty`），验证 JSON 标签与零值不污染其他接口
- [x] 1.2 实现按本页 `user_id` 批量 JOIN `subscription_plans` 的查询：仅 `active` 且未过期，带上 `title`/`price_amount`，按用户分组填回；验证多用户混合场景的表测通过（多生效 / 仅过期 / 无订阅 / 套餐缺失回退）
- [x] 1.3 在 `GetAllUsers` 与 `SearchUsers` 装配路径调用批量填充；验证列表与搜索分页响应含摘要且不依赖每用户单独订阅接口

## 2. Frontend users table labels

- [x] 2.1 扩展 `web/src/features/users/types.ts` 用户 schema，解析可选 `active_subscriptions`；验证类型与列表响应兼容（字段缺失当空数组）
- [x] 2.2 在 `users-columns.tsx` 于分组与角色之间新增订阅列：标签展示套餐名与 `$` 价格，多标签换行，空状态「无订阅」；验证组件/列行为测试覆盖多标签与空状态
- [x] 2.3 为新增 UI 文案补齐 i18n（含 `bun run i18n:sync` 或项目约定流程）；验证受支持语言有对应键且页面切换语言可见

## 3. Integration check

- [x] 3.1 本地或测试环境打开用户管理页：有生效订阅的用户可见标题+价格标签，无订阅显示空状态，行操作订阅弹窗仍可用；验证与 `openspec validate show-user-subscription-labels` 通过

## Workflow follow-up

- 实现与评审通过后归档本 change，将 `admin-user-subscription-labels` 同步进主 specs。
