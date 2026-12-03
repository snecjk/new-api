# Design

## Context

动机与范围见 `proposal.md`，行为契约见 `specs/relay-observability/spec.md`。现状：

| 位置 | 已有行为 |
| --- | --- |
| `controller/relay.go:87` | 追踪启用且协议受支持时创建根 span；此时已完成鉴权，`c.GetInt("id")` 可用，但请求体尚未解析 |
| `controller/relay.go:164` | `GetAndValidateRequest` 之后调用 `GenRelayInfo`，`RelayInfo.Request` 与 `UserId` 就绪；首个 generation 尚未创建 |
| `pkg/observability/trace.go:97` | 根 span 写入共同属性；`RootSpanStart.SessionID` 目前来自请求头 |
| `pkg/observability/trace.go:167` | `StartGeneration` 从根复制 `environment`、`request_id`、`sessionID` |
| `common/redis.go` | 已有 `RedisEnabled`、`RDB`、`RedisGet/RedisSet`；可复用连接，但追踪路径不能阻塞请求 |
| `pkg/observability/capture.go` | 已有按协议的文本提取与 `TextCapture` 有界缓冲，可复用于首条用户消息 |

线上数据表明绝大多数请求没有会话头，因此自动分组必须在无客户端配合时工作。

## Goals / Non-Goals

**Goals:** 在不改变显式头语义的前提下，为无头请求提供可预测的自动会话；所有派生都旁路于请求、计费与既有追踪属性；状态依赖可降级。

**Non-Goals:** 不做会话内容存储、不把原文导出、不解析 `previous_response_id`/`prompt_cache_key`、不改变 trace 范围、不在请求路径上做跨节点强一致。

## Decisions

### 1. 优先级与生成时点

```text
explicit header (valid)  -> use as-is
explicit header (invalid)-> no session (suppress auto)
no header:
  strategy=auto  -> fingerprint (A)  -> else idle window (B)
  strategy=idle  -> idle window (B)
  strategy=header-> no session
```

- 显式头在根 span 创建时读取并归一化。只要候选头 trim 后非空，就把根标记为 `sessionLocked`：即使校验失败也不再自动生成，保持“调用方试图指定会话”的语义。
- `header` 策略可完全恢复上线前的行为。
- 指纹需要解析后的请求，因此在 `GenRelayInfo` 之后、预扣费和首个 generation 之前调用 `RootSpan.SetSessionID`。此时根 span 尚未结束，属性可安全追加；generation 在更晚的 handler 中创建，能复制到同一值。
- 活动间隔只需要用户 ID，也在同一时点解析，避免两条路径。

### 2. 指纹只覆盖稳定前缀，且输出不可逆

指纹输入（以 `\x00` 分隔）：

```text
"v1" + userID + requestUser + firstUserText[:4096]
```

- `userID` 来自已鉴权用户，隔离不同用户；`requestUser` 取请求体 `user`（OpenAI/Responses）或 `metadata.user_id`（Claude），用于同一 token 下区分终端用户；`firstUserText` 是第一条 role=user 的文本。
- HMAC-SHA256 密钥使用 `LANGFUSE_SECRET_KEY`；不新增密钥。输出 `auto-` + 前 16 字节的十六进制（37 字符），满足 200 字符上限。
- 文本只保留前 4096 字节后参与哈希，不做 UTF-8 边界修正：同一文本在每轮截断结果一致，哈希稳定；不导出、不记录原文。
- 只提取已知文本块（复用 `appendText` / `appendGeminiParts`），忽略工具调用、图片、推理与任意嵌套对象；没有文本时返回空，触发回退。
- Responses 的 `input` 可能是字符串或数组；复用现有 `rawValues`/`rawField` 逐项扫描，取第一个 role=user 或 `input_text` 文本，不整体反序列化。
- 同一用户、相同开场白会合并；动态首条消息会拆分；这是已记录的取舍。密钥轮换会重新计算自动会话 ID，旧会话保留。

### 3. 活动间隔状态是可降级的旁路缓存

- 键按用户隔离：`langfuse:session:idle:<ns>:<userID>`，`<ns>` 为 `BaseURL+PublicKey` 的短哈希，避免共享 Redis 的不同 Langfuse 项目互串。
- 一次请求：取现有值且未过期 → 复用并续期；否则生成 `auto-idle-<userID>-<unix>-<random>` 并写入 TTL。
- Redis 路径使用 `SetNX` 处理并发首请求；`SetNX` 失败后再 `Get` 收敛。所有 Redis 操作使用独立 `context.WithTimeout(..., 200ms)`，任何错误或未启用都退化为进程内状态。
- 进程内状态为 `map[userID]{id, expiresAt}` + mutex；写入时清理过期项，超过 10k 条时淘汰最早过期项。时钟通过包内 `now` 变量注入，测试不使用 sleep。
- 多实例且无 Redis 时各自维护状态，会话可能分裂；文档明确要求共享 Redis 才能跨实例稳定。

### 4. 属性与隐私边界

- 新增 `AttrUserID = "langfuse.user.id"`。用户 ID 大于 0 时写入根与每个 generation。
- 新增 `AttrMetadata + ".user_agent"`。User-Agent 在根创建时从 `c.Request.UserAgent()` 取得，去除控制字符、trim、按 UTF-8 安全截断到 200 字节，空值不写；generation 复制该值。
- 不新增 `token_id`、邮箱、认证头或原始消息。User-Agent 是客户端可控文本，只用于识别，不参与分组。
- 指纹与活动间隔失败只降级为“无会话属性”，不返回错误、不改变业务响应。

### 5. 配置与校验沿用现有严格模式

| 变量 | 默认 | 约束 |
| --- | --- | --- |
| `LANGFUSE_SESSION_STRATEGY` | `auto` | `auto` / `idle` / `header`；其他值使追踪配置校验失败 |
| `LANGFUSE_SESSION_IDLE_MINUTES` | `30` | 整数 1..1440；非法值使追踪配置校验失败 |

- 与 `SampleRate` 等现有字段一致：非法配置输出脱敏诊断并禁用导出，不阻断网关启动。
- `header` 策略下仍校验空闲分钟数，保持配置简单；该值不参与运行。
- 自动会话始终随 `LANGFUSE_ENABLED` 开关；禁用时不读取请求、不访问 Redis。

### 6. 实现边界

- `pkg/observability` 拥有策略、指纹、状态与属性；可导入 `relaykit/dto` 与根 `common`，不导入 controller/relay/service。
- `RootSpan` 增加 `sessionLocked`、`userID`、`userAgent` 字段；新增 `SetSessionID(raw)` 与 `SetUser(userID)`。`StartRootSpan` 接收 `UserAgent`，`StartGeneration` 复制会话、用户与 UA。
- `controller/relay.go` 只做两处接入：根创建时传头候选与 UA；`GenRelayInfo` 后调用 `SetUser` 与自动会话解析。协议文本提取全部留在 observability，避免 controller 膨胀。
- 不在请求路径创建 goroutine；Redis 调用同步但有 200ms 上限，失败即降级。

## Risks / Trade-offs

- [只发最新一条消息的客户端在 `auto` 下一轮一会话] → 文档给出 `idle` 策略；运营方可按实际客户端切换。
- [同一用户相同开场白合并] → 已记录；`requestUser` 与用户 ID 降低跨用户碰撞概率。
- [动态首条消息（含时间戳）导致拆分会话] → 首条 user 消息通常稳定；若客户端把时间戳写进 user 消息，需改用 `idle`。
- [HMAC 摘要暴露“开场白是否相同”] → 只在运营方自己的 Langfuse 项目内可见；不导出原文，密钥不离开部署环境。
- [Redis 抖动增加请求尾延迟] → 200ms 上限并降级到内存；失败不阻断请求。
- [多实例无 Redis 时会话分裂] → 文档明确；建议共享 Redis。
- [自动分组改变既有 trace 形状] → `header` 策略一键回滚；默认策略在升级说明中标注。

## Migration Plan

1. 随镜像发布，默认 `auto` / 30 分钟；也可先设 `header` 保持现状。
2. 观察 Sessions：若同一对话被拆成多条会话，切换到 `idle` 并重启；若发现用户/客户端归属不清，用新增的 `langfuse.user.id` 与 `user_agent` 定位。
3. 回滚：设置 `LANGFUSE_SESSION_STRATEGY=header` 并重启，或回退镜像；无数据库/配置迁移。

## Open Questions

无。策略、指纹输入、状态降级与默认值均已确认。
