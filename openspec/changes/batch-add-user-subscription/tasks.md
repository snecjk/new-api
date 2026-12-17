# Tasks

## 1. 后端

- [x] 1.1 在 `model/subscription.go` 新增 `AdminBatchBindSubscription`（单事务、失败带用户 ID、提交后刷新分组缓存），添加测试覆盖成功与任一用户超限时全部回滚，`go test ./model/...` 通过
- [x] 1.2 在 `controller/subscription.go` 新增批量 handler（参数校验、去重、上限 100、审计），在 `router/api-router.go` 注册 `POST /subscription/admin/users/subscriptions/batch`，添加参数校验测试（空、101 个、非法 ID），`go build ./... && go test ./controller/...` 通过

## 2. 前端

- [x] 2.1 在 `web/src/features/subscriptions/api.ts`（与其他管理员订阅接口放在一起）增加批量添加订阅请求函数，`bun run typecheck` 通过
- [ ] 2.2 新增批量添加订阅弹窗（套餐下拉、未选禁用确认、成功后清空勾选并刷新、失败 toast 显示错误），通过 `preActions` 在勾选时显示按钮；浏览器中验证按钮显隐与成功/失败流程
- [x] 2.3 补齐新文案的 i18n（en/zh/zh-TW/fr/ru/ja/vi），`bun run i18n:sync` 无缺失
