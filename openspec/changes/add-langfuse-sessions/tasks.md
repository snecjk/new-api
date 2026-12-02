# Tasks

## 1. 会话标识提取

- [ ] 1.1 在 observability 包定义会话头常量（`langfuse-session-id`、`X-Session-Id`）与候选选择逻辑：按顺序取第一个 trim 后非空的头值；不读取请求体、用户或 token。用表驱动测试覆盖双头、仅次选头、仅空白值、双头皆缺失与大小写不同的头名。
- [ ] 1.2 在 `controller/relay.go` 创建根 span 前调用候选选择，并把结果放入 `RootSpanStart`；测试断言合法头值进入根 span 上下文，非法主头存在时不使用次选头。

## 2. 属性归一化与导出

- [ ] 2.1 增加 `langfuse.session.id` 属性常量与归一化函数：trim、非空、≤200、仅 0x20–0x7E；表驱动测试覆盖空串、纯空白、200/201 字符边界、控制字符、换行、非 ASCII 与合法值，断言非法值返回空且不截断。
- [ ] 2.2 `StartRootSpan` 仅在归一化结果非空时写入 `langfuse.session.id`；用内存 exporter 断言有值时属性存在、无值或非法时不写空属性，且既有 `request_id`/`environment` 属性不变。
- [ ] 2.3 `StartGeneration` 从根复制同一会话值到每个 generation；用两次渠道尝试的 fixture 断言根与全部 generation 的会话值一致，无会话时全部缺失。

## 3. 文档

- [ ] 3.1 在 `docs/langfuse-cloud-tracing.md` 增加会话接入章节：头优先级、200 字符与可打印 ASCII 校验、非法值丢弃且不回退、无头时行为不变；同时说明会话回放依赖 `LANGFUSE_CAPTURE_CONTENT`、工具/推理正文需各自开关、`LANGFUSE_SAMPLE_RATE < 1` 会缺轮次。核对文档中的示例可在现有接口上直接执行。
- [ ] 3.2 确认 `.env.example` 与 compose 无需新增变量，并在文档中明确会话能力不引入配置项；用 `git diff -- .env.example docker-compose.yml` 确认无会话相关改动。

## 4. 集成验证

- [ ] 4.1 扩展 observability 的 OTLP 集成测试，解码实际导出的 protobuf，断言 `langfuse.session.id` 同时出现在根与 generation span，且值与请求头一致；运行 `go test ./pkg/observability/...` 通过。
- [ ] 4.2 运行 `go test ./controller/... ./relay/...` 与根模块 `go build ./...`，确认既有追踪、计费与 relay 行为无回归；记录失败是否与本次改动相关。
- [ ] 4.3 执行 `openspec validate add-langfuse-sessions --strict` 通过，并核对 spec、design、tasks 与实现边界一致。
- [ ] 4.4 在目标 Langfuse 实例用同一 `langfuse-session-id` 连续发起三次请求，确认 Sessions 中出现同一会话下的三个 trace；不带头的请求不归入任何会话。真实实例或凭据不可用时保持本项未完成，不用离线 fixture 代替验收。
