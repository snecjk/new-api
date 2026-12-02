# Spec Delta

## ADDED Requirements

### Requirement: Caller-supplied session identity

系统 SHALL 从 relay 请求头中读取会话标识：优先 `langfuse-session-id`，该头缺失或为空时使用 `X-Session-Id`。系统 MUST 按顺序取第一个非空的候选值，并 MUST NOT 从请求体字段、网关用户 ID、token ID 或对话内容推导会话标识。取到的值 trim 后原样作为会话标识，不添加前缀或命名空间。

#### Scenario: Explicit Langfuse header

- **WHEN** 请求同时携带 `langfuse-session-id: conv-123` 和 `X-Session-Id: other-456`
- **THEN** 系统使用 `conv-123` 作为本次请求的会话标识

#### Scenario: Generic header fallback

- **WHEN** 请求未携带 `langfuse-session-id`，只携带 `X-Session-Id: conv-789`
- **THEN** 系统使用 `conv-789` 作为本次请求的会话标识

#### Scenario: No session header

- **WHEN** 请求未携带上述任一会话头，或两个头的值 trim 后都为空
- **THEN** 本次请求不产生会话标识，且不读取请求体或用户信息来替代

### Requirement: Session identity validation

系统 MUST 只接受 trim 后非空、长度不超过 200 个字符、且仅含可打印 US-ASCII 字符（0x20–0x7E）的会话标识。校验失败时 MUST 丢弃整个值并将其视为未提供，MUST NOT 截断、清洗后复用或回退到另一个头。丢弃会话标识 MUST NOT 影响请求转发、鉴权、计费、重试或既有追踪属性。

#### Scenario: Oversized session id

- **WHEN** 会话头的值 trim 后有 201 个字符
- **THEN** 系统不写会话属性，请求正常转发，其他追踪属性保持不变

#### Scenario: Non-printable characters

- **WHEN** 会话头的值包含控制字符、换行或非 ASCII 字符
- **THEN** 系统丢弃该值，不向 Langfuse 导出该会话标识

#### Scenario: Invalid primary header does not fall back

- **WHEN** `langfuse-session-id` 有值但校验失败，同时 `X-Session-Id` 有合法值
- **THEN** 系统不使用 `X-Session-Id`，本次请求不产生会话标识

### Requirement: Consistent session attribute on exported spans

当会话标识有效且追踪启用时，系统 MUST 在请求根 observation 上写入 `langfuse.session.id`，并在该请求的每个 generation observation（包含每次渠道重试）上写入同一值。无有效会话标识时，上述 observation MUST NOT 写入空的 `langfuse.session.id` 属性。该属性 MUST NOT 替换、合并或改变 `langfuse.trace.name`、`langfuse.environment`、`langfuse.observation.metadata.request_id` 等既有属性的语义。

#### Scenario: Session spans one trace with retries

- **WHEN** 一次请求携带合法会话标识，并因渠道失败重试两次后成功
- **THEN** 根 observation 和三个 generation observation 都携带相同的 `langfuse.session.id`，Langfuse 将本次 trace 归入该会话

#### Scenario: Multiple traces share a session

- **WHEN** 同一会话标识连续出现在多轮 relay 请求中
- **THEN** 每个请求各自形成独立 trace，并在 Langfuse Sessions 中归入同一个会话

#### Scenario: No session attribute when absent

- **WHEN** 请求未提供合法会话标识
- **THEN** 导出的根与 generation observation 均不含 `langfuse.session.id` 属性，其余属性与当前行为一致
