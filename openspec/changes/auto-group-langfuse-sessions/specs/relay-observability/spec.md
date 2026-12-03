# Spec Delta

## ADDED Requirements

### Requirement: Automatic session strategy

当请求没有有效显式会话头时，系统 SHALL 按 `LANGFUSE_SESSION_STRATEGY` 生成会话标识：`auto`（默认）先使用首条用户消息指纹，无法提取时回退到用户活动间隔；`idle` 只使用活动间隔；`header` 不自动生成。显式头存在但校验失败时 MUST 抑制自动生成，不得静默改用其他来源。

#### Scenario: Auto strategy uses the fingerprint

- **WHEN** 策略为 `auto`，请求未带会话头，且能提取首条用户消息
- **THEN** 会话标识来自对话指纹，同一段对话的后续请求得到相同标识

#### Scenario: Idle strategy ignores content

- **WHEN** 策略为 `idle`，请求未带会话头
- **THEN** 不读取首条用户消息，只按用户活动窗口生成会话标识

#### Scenario: Header strategy keeps legacy behavior

- **WHEN** 策略为 `header`，请求未带会话头
- **THEN** 不生成会话标识，导出的 trace 与启用自动分组前一致

#### Scenario: Invalid explicit header suppresses auto

- **WHEN** 请求携带的 `langfuse-session-id` 超过 200 字符且策略为 `auto`
- **THEN** 该请求不生成任何会话标识，不使用 `X-Session-Id`，也不回退到指纹或活动间隔

### Requirement: Conversation fingerprint

指纹 MUST 使用 HMAC-SHA256 计算，输入包含已鉴权用户 ID、请求体中的 user 标识（存在时）与首条用户消息文本；文本截断至 4096 字节，输出以 `auto-` 开头的固定长度十六进制串。相同输入 MUST 产生相同标识，系统 MUST NOT 导出或记录首条消息原文。

#### Scenario: Stable across conversation turns

- **WHEN** 同一用户连续请求，且每轮请求的首条用户消息文本相同
- **THEN** 每轮得到同一会话标识，即使后续轮次追加了更多消息

#### Scenario: Different openings stay separate

- **WHEN** 同一用户的两段对话首条用户消息不同
- **THEN** 两段对话得到不同会话标识

#### Scenario: Long first message is truncated consistently

- **WHEN** 首条用户消息超过 4096 字节，且后续轮次以相同前缀开始
- **THEN** 指纹只使用截断后的前缀，仍得到同一会话标识

#### Scenario: No user text falls back

- **WHEN** 请求没有可提取的用户消息文本
- **THEN** 指纹为空，系统按策略回退到活动间隔或不分组的路径

### Requirement: Idle-window session state

在 `idle` 策略或指纹不可用时，系统 SHALL 按用户维护活动窗口：相邻请求间隔小于 `LANGFUSE_SESSION_IDLE_MINUTES`（默认 30）时复用同一标识，否则生成新标识。状态 SHALL 优先存储在 Redis；Redis 未启用或读写失败时 MUST 退化为进程内状态。读写 MUST 受短超时约束。

#### Scenario: Requests within the window share a session

- **WHEN** 同一用户的两次请求间隔小于配置的分钟数
- **THEN** 两次请求得到同一会话标识，窗口随每次请求续期

#### Scenario: Idle beyond the window starts a new session

- **WHEN** 同一用户的请求间隔超过配置的分钟数
- **THEN** 本次请求得到新的会话标识

#### Scenario: Redis failure degrades to memory

- **WHEN** Redis 未启用或本次读写返回错误
- **THEN** 使用进程内状态继续分组，请求不被阻塞或失败

#### Scenario: Users do not share idle sessions

- **WHEN** 两个不同用户在同一时间窗口内请求
- **THEN** 各自的会话标识互不相同

### Requirement: Session user and client attributes

系统 SHALL 在请求根 observation 与每个 generation observation 上写入 `langfuse.user.id`（已鉴权用户 ID，大于 0 时）和 `langfuse.observation.metadata.user_agent`（最多 200 字节、去除控制字符、空值省略）。这些属性 MUST NOT 包含密钥、认证头或消息原文。

#### Scenario: User id identifies the caller

- **WHEN** 已鉴权用户的 ID 为 42 并产生 trace
- **THEN** 根与每个 generation 的 `langfuse.user.id` 均为 `42`

#### Scenario: User agent is bounded and sanitized

- **WHEN** 请求的 User-Agent 超过 200 字节或包含控制字符
- **THEN** 导出的值被截断到 200 字节以内且不含控制字符

#### Scenario: Missing user agent is omitted

- **WHEN** 请求没有 User-Agent
- **THEN** 不写入该属性，而不是写入空值

### Requirement: Automatic session configuration

`LANGFUSE_SESSION_STRATEGY` SHALL 只接受 `auto`、`idle`、`header` 之一；`LANGFUSE_SESSION_IDLE_MINUTES` SHALL 为 1 到 1440 的整数。取值非法时 MUST 沿用既有追踪配置失败语义：输出脱敏诊断并禁用导出，网关启动与其他业务不受影响。

#### Scenario: Valid automatic session configuration

- **WHEN** 策略为 `auto` 且空闲分钟数为 30
- **THEN** 追踪正常启用，自动会话按策略工作

#### Scenario: Invalid strategy disables tracing

- **WHEN** `LANGFUSE_SESSION_STRATEGY` 为未知值
- **THEN** 追踪配置校验失败，导出被禁用并输出脱敏诊断

#### Scenario: Invalid idle minutes disables tracing

- **WHEN** `LANGFUSE_SESSION_IDLE_MINUTES` 为 0、负数或大于 1440
- **THEN** 追踪配置校验失败，导出被禁用并输出脱敏诊断

### Requirement: Session derivation failure isolation

指纹计算、会话状态读写或属性写入失败 MUST 只使该请求缺少会话相关属性；MUST NOT 改变响应结果、计费、重试、采样或既有追踪属性，MUST NOT 把首条用户消息原文写入日志或导出。

#### Scenario: Store failure does not affect the request

- **WHEN** 活动间隔状态读写超时或报错
- **THEN** 模型请求、计费与响应保持正常，仅该次 trace 可能没有会话属性

#### Scenario: Derivation never logs content

- **WHEN** 指纹计算或状态操作失败并输出诊断
- **THEN** 日志与导出中不包含首条用户消息文本或 User-Agent 之外的请求内容
