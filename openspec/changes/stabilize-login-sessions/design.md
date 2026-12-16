# Design

## Context

- `common.SessionSecret` 默认 `uuid.New()`，派生 access/refresh 签名与会话缓存 key；`common.InitEnv()` 早于 `model.InitDB()`，但 DB 初始化前无人使用该密钥。
- slave 节点跳过 `migrateDB`。
- `service.createLoginSession` 在活跃数 ≥ 上限时返回 `ErrUserSessionLimit`。

## Decisions

### D1：密钥存专用表 `system_secrets`
- 模型 `SystemSecret{Name(PK, size 64), Value(text), CreatedAt}`，行 `session_secret`。不放 options 表，避免进入 `OptionMap` 和管理员接口。
- `model.InitDB()` 后、`authz.Init` 前加载：显式 `SESSION_SECRET` 直接跳过；否则 `AutoMigrate` 该表（所有节点执行，幂等）→ `OnConflict DoNothing` 插入随机值 → 按主键回读并采用回读值（并发首启收敛到同一值）→ 设置 `SessionSecret`，未显式设置 `CRYPTO_SECRET` 时同步 `CryptoSecret`。
- 加载失败直接 `FatalLog`，不回退随机密钥。

### D2：上限时同步淘汰
- 签发上限检查在前；活跃数 ≥ 上限时按 `last_active_at ASC, created_at ASC` 撤销 `activeCount - limit + 1` 条，原因 `session_limit_evicted`，复用 `revokeUserSessions` 的 deny fence → 加锁更新 → 缓存 tombstone 流程。
- 并发登录可能短暂超出上限，可接受。

## Risks / Trade-offs

- [首次升级全员登出一次] → 发布说明注明。
- [密钥存 DB] → 需要更高安全性时显式设置 `SESSION_SECRET`。
- [`CryptoSecret` 变化导致 Redis token 缓存 key 变化] → 仅一次缓存未命中。
