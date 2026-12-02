# Design

## Context

动机与范围见 `proposal.md`，行为契约见 `specs/relay-observability/spec.md`。与本次相关的现状：

| 位置 | 已有行为 |
| --- | --- |
| `controller/relay.go:87` | 追踪启用且协议受支持时，在进入 relay 处理前创建根 span；此时已完成鉴权，但尚未解析请求体 |
| `pkg/observability/trace.go:97` | `StartRootSpan` 写入 `langfuse.trace.name`、`langfuse.environment`、`langfuse.trace.metadata.request_id` 等共同属性，并保存 `RootSpanStart` |
| `pkg/observability/trace.go:167` | `StartGeneration` 从根 span 复制 `environment`、`request_id`、`trace.name` 到每次 generation，重试各自一条 |
| `pkg/observability/attempt.go` | attempt 生命周期独立，根结束时读取最后一次 attempt 的快照；共同属性必须显式复制，不能依赖可变 context 指针 |
| 本体 Langfuse 4.91 源码 `OtelIngestionProcessor.ts:2787` | 服务端按 `langfuse.session.id` → `session.id` → `gen_ai.conversation.id` → metadata 变体的顺序提取会话 ID |

当前链路没有任何会话属性，因此同一对话的多个请求在 Langfuse 中是完全独立的 trace。

## Goals / Non-Goals

**Goals:** 用最小、可关闭的改动把调用方提供的会话标识映射为 Langfuse 会话；保持导出旁路、属性一致性和失败隔离不变；非法输入只影响会话属性本身。

**Non-Goals:** 不实现会话状态存储、不做跨节点会话推导、不解析请求体或用户信息来自动生成会话 ID、不改变 trace 命名或正文捕获、不新增环境变量或管理页面。

## Decisions

### 1. 会话来源只有请求头，且由调用方负责稳定性

采用 `langfuse-session-id` 优先、`X-Session-Id` 回退的固定顺序，取第一个 trim 后非空的候选值。名称与 Langfuse 官方 AI Gateway 的 `langfuse-session-id` 约定一致，`X-Session-Id` 覆盖通用客户端。

考虑过但否决：

- `previous_response_id` 链：需要维护 response id → 会话根映射及 TTL，首轮无标识，多节点/重启后不一致，超出本次最小改动。
- 内容指纹（首条 system + user 的 HMAC）：系统提示变化即拆分会话，短文本可被枚举，且需要额外盐值配置。
- 网关用户/token ID：粒度是“一个人的所有请求”，与 Langfuse 的会话语义不符。
- 内置 Playground 自动生成会话：可作为后续增量，不在本次范围。

会话 ID 原样使用，不加用户前缀。这样调用方可以直接用自己的会话 ID 在 Langfuse 中检索；跨用户碰撞由调用方使用唯一值避免，文档明确说明。若将来需要隔离，可在不改变协议的前提下另行增加前缀策略。

### 2. 属性名使用 `langfuse.session.id`

Langfuse 优先读取该键，且与本项目已有 `langfuse.*` v4 属性命名一致。不额外写 `session.id` 或 `gen_ai.conversation.id`，避免同一语义出现两个来源和不同优先级带来的歧义。会话 ID 写在根 observation 上即可确定 trace 归属；同时复制到每个 generation，是为了与现有共同属性模式一致，并覆盖 Langfuse 对子 span 更新 trace 字段的处理。

### 3. 校验放在网关，失败即丢弃

规则：trim 后非空、≤200 字符、仅 0x20–0x7E。理由：

- 200 是 Langfuse 服务端的丢弃阈值，提前丢弃可避免“看起来设置了但服务端没有”的静默差异。
- 截断会产生两个不同会话合并的风险，比丢弃更糟；Langfuse 自身也是丢弃超长值。
- 可打印 ASCII 校验阻断换行/控制字符注入属性值，非 ASCII 在 Langfuse 侧可能被丢弃。

主头有值但校验失败时，不回退到次选头：静默回退会掩盖客户端错误，也让同一请求的归属取决于头的排列。校验失败只影响会话属性，不产生请求级错误。

实现上，controller 只负责按优先级选出候选头（未信任输入），`RootSpanStart.SessionID` 保存该候选值；归一化与属性写入集中在 observability 包，紧邻属性契约，并可单独表驱动测试。

### 4. 无会话标识时不写空属性

`langfuse.session.id` 是可选属性。没有有效值时完全不写，而不是写空字符串；Langfuse 对空值同样视为无会话，但省略可以保持导出的 trace 与当前字节级一致，便于回归对比。

### 5. 读取时点与生命周期

在 `controller/relay.go` 创建根 span 前读取请求头：此时鉴权已完成，头已可用，无需等待请求体解析，也不增加一次 body 读取。generation 在 `StartGeneration` 中从根读取并复制，与 `request_id` 一致；不通过 context baggage 传递，避免会话元数据随模型调用流出（与既有设计决策一致）。

不新增配置项：头名称固定，空值路径为零成本。若未来需要自定义头名，可再加 `LANGFUSE_SESSION_HEADER`，本次不为假设需求增加配置面。

## Risks / Trade-offs

- [调用方复用同一个会话 ID 指向不同用户，导致会话合并] → 文档要求每段对话使用唯一值；不启用命名空间是用户明确选择的取舍。
- [会话详情页看不到对话内容] → 会话分组与 `LANGFUSE_CAPTURE_CONTENT` 无关，但回放依赖正文捕获；文档同时说明工具/推理正文需要各自开关。
- [采样率小于 1 时会话缺轮次] → 已有采样语义不变；文档说明会话完整性受采样影响。
- [客户端伪造会话 ID 干扰分析] → 值只用于分组，不参与鉴权/计费；固定属性键 + ASCII 校验，无注入面。
- [请求头被中间代理剥离] → 会话属性缺失但业务不受影响；诊断上表现为“有 trace 无会话”，可由文档中的排查步骤定位。

## Migration Plan

1. 随现有镜像发布，默认无行为变化；`LANGFUSE_ENABLED=false` 时不读取也不导出。
2. 调用方在每轮请求带 `langfuse-session-id`（或 `X-Session-Id`），在目标 Langfuse 项目确认同一会话下出现多个 trace；若看不到内容，检查正文捕获开关。
3. 回滚：调用方停止发送头，或回退镜像；无数据库/配置迁移。

## Open Questions

无。会话来源、头优先级、命名空间取舍与首期排除项均已确认。
