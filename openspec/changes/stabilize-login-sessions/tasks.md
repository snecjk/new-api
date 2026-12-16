# Tasks

## 1. 签名密钥持久化

- [x] 1.1 新增 `model.SystemSecret` 及加载函数（显式 env 跳过 / AutoMigrate / OnConflict DoNothing 插入 / 回读），`common` 提供设置生效密钥入口并处理 `CryptoSecret` 回退；验证 SQLite testify 表测覆盖首次生成、重复加载同值、不覆盖已有值、显式 env 不读写表
- [x] 1.2 `main.go` 在 `model.InitDB()` 后调用加载函数，失败 `FatalLog`；更新 `docker-compose.yml` 中 `SESSION_SECRET` 注释；验证未设 `SESSION_SECRET` 重启后 refresh 仍成功

## 2. 活跃会话上限淘汰

- [x] 2.1 `model` 新增按最久未活跃撤销 N 条会话的函数（复用现有撤销流程），`createLoginSession` 达上限时调用而非报错；验证 testify 测试：上限时登录成功、被淘汰会话 refresh 返回 revoked、签发超限仍 429 且不淘汰

## 3. 集成验证

- [x] 3.1 `go build ./...` 与受影响包测试通过，`openspec validate stabilize-login-sessions` 通过
