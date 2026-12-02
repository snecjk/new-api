# Proposal

## Why

当前 new-api 已把每次 relay 请求导出为独立 trace，但没有携带会话标识，Langfuse 只能逐个查看请求，无法用 Sessions 视图把同一段多轮对话的多个 trace 串起来。Langfuse 服务端按 observation 上的 `sessionId` 分组（优先读取 `langfuse.session.id`），因此只需在既有导出链路上补一个受控属性即可获得会话能力。

## What Changes

- 在 relay 入口识别调用方提供的会话头：`langfuse-session-id` 优先，其次 `X-Session-Id`。这两个名称与 Langfuse 官方 AI Gateway 的会话头约定一致，并兼容通用客户端习惯。
- 对取到的值执行本地校验：trim 后非空、不超过 200 个字符、仅可打印 US-ASCII；任意一项不满足就整值丢弃，不截断、不派生、不猜测。
- 请求根 span 写入 `langfuse.session.id`，每次上游调用的 generation span 从根复制同一值，保证同一 trace 内一致；这与现有 `request_id`、`environment` 的共同属性模式相同。
- 不新增环境变量、不新增管理页面、不改变默认行为：请求不带上述头时，导出的 trace 与当前完全一致。
- 同步接入文档，说明会话分组的来源、校验规则，以及会话回放依赖正文捕获、采样率会切分会话等已知边界。

不在本次范围：从 `previous_response_id` 链推导会话、按对话内容指纹自动分组、`langfuse.user.id` 用户追踪、内置 Playground 自动生成会话 ID、按用户或 token 对会话 ID 做命名空间隔离。这些均可作为后续增量，不阻塞本次分组能力。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `relay-observability`: 新增「Langfuse 会话分组」要求——受控请求头映射为 `langfuse.session.id`，并在根与 generation span 上保持一致；非法值丢弃且不影响既有追踪与业务行为。

## Impact

- 代码：`pkg/observability/trace.go`（属性常量、`RootSpanStart`、根与 generation 写入）、`controller/relay.go`（读取与校验请求头）；`pkg/observability/config.go` 仅在需要常量或校验辅助时涉及，不新增配置项。
- 测试：observability 包的属性映射与校验测试、OTLP 集成测试中增加 session 属性断言；controller 层覆盖头优先级与非法值丢弃。
- 文档：`docs/langfuse-cloud-tracing.md` 增加会话接入与边界说明；`.env.example` 无新增变量。
- 无数据库、前端、计费、relaykit 公共 API 变更；不改变采样、正文捕获、导出失败隔离等既有契约。
