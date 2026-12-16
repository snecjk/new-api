## ADDED Requirements

### Requirement: 签名密钥跨重启保持稳定

未配置 `SESSION_SECRET` 时，系统 SHALL 在首次启动生成随机签名密钥并持久化到主数据库，后续启动及共享同一数据库的节点 MUST 复用该密钥。配置了 `SESSION_SECRET` 时 MUST 使用环境变量。未配置 `CRYPTO_SECRET` 时 MUST 回退到最终生效的签名密钥。持久化密钥 MUST NOT 通过配置读取接口暴露。

#### Scenario: 重启后会话仍有效
- **WHEN** 未配置 `SESSION_SECRET`，用户登录后服务重启
- **THEN** 用户的 refresh cookie 仍能换取新的 access token，无需重新登录

#### Scenario: 多节点同时首次启动
- **WHEN** 共享同一数据库的多个节点在尚无持久化密钥时同时启动
- **THEN** 所有节点使用同一个密钥

#### Scenario: 显式配置优先
- **WHEN** 配置了 `SESSION_SECRET`
- **THEN** 系统使用该值，数据库中的持久化密钥不被使用也不被修改

### Requirement: 活跃会话达到上限时淘汰最久未活跃的会话

创建登录会话时若活跃会话数已达 `USER_SESSION_ACTIVE_LIMIT`，系统 SHALL 撤销最久未活跃的会话以腾出名额并成功登录，MUST NOT 返回 `AUTH_SESSION_LIMIT`。24 小时签发上限行为 MUST 不变。

#### Scenario: 达到上限时登录成功
- **WHEN** 用户活跃会话数等于上限并再次登录
- **THEN** 登录成功，最久未活跃的会话被撤销，其 refresh 请求返回 401

#### Scenario: 签发上限仍生效
- **WHEN** 用户 24 小时内创建的会话数已达 `USER_SESSION_ISSUANCE_LIMIT`
- **THEN** 登录返回 429 `AUTH_SESSION_ISSUANCE_LIMIT`，且不撤销任何会话
