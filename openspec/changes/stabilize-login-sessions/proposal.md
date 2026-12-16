# Proposal

## Why

未设置 `SESSION_SECRET` 时签名密钥每次启动随机生成，重启后所有用户被登出；失效的旧会话仍占用活跃名额，积满 50 条后用户无法再登录。

## What Changes

- 未设置 `SESSION_SECRET` 时，首次启动生成密钥并持久化到数据库，之后重启及共享该数据库的节点复用；显式设置的环境变量仍优先。
- 活跃会话达到上限时，撤销最久未活跃的会话后正常登录，不再返回 `AUTH_SESSION_LIMIT`。

## Capabilities

### New Capabilities
- `auth/login-session`: 登录会话的签名密钥稳定性与活跃会话上限处理。

### Modified Capabilities

## Impact

- 后端：`common/init.go`、`main.go`、`model/`（新增 `system_secrets` 表、按最久未活跃撤销会话）、`service/auth_session.go`。
- 首次升级（此前未设 `SESSION_SECRET`）时所有用户会被登出一次。
