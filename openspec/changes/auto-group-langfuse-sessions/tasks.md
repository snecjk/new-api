# Tasks

## 1. 配置与部署变量

- [x] 1.1 在 `pkg/observability/config.go` 增加 `SessionStrategy`（默认 `auto`）与 `SessionIdleMinutes`（默认 30），实现环境变量读取与 `auto/idle/header`、1..1440 校验；表驱动测试覆盖默认值、三个合法策略、未知策略、0/负数/1441 分钟与禁用追踪时不校验。
- [x] 1.2 在 `.env.example` 与 `docker-compose.yml` 增加两个变量的注释示例，默认与代码一致；用 `grep` 核对变量名、默认值，确认不含真实密钥。

## 2. 指纹派生（A）

- [x] 2.1 在 `pkg/observability` 实现按协议提取首条用户消息与请求体 user 标识：OpenAI Chat、Claude、Gemini、Responses（字符串/数组 input），复用 `appendText`/`appendGeminiParts`/`rawValues`；表驱动测试覆盖字符串内容、文本块数组、跳过 system/assistant/tool/图片、Gemini 非 user 角色、空内容与缺失 user 字段。
- [x] 2.2 实现 HMAC-SHA256 指纹：输入版本、用户 ID、请求 user、首条文本前 4096 字节，输出 `auto-` + 32 位十六进制；测试覆盖同输入稳定、不同用户/开场白不同、超长截断稳定、空文本返回空、输出长度 ≤200，并断言函数返回与日志中不含原文。

## 3. 活动间隔会话（B）

- [x] 3.1 实现可注入后端与时钟的空闲会话存储：Redis 使用 `SetNX` + `Get` 收敛并发首请求，所有操作受 200ms 超时约束，失败或无 Redis 时退化到进程内 map；测试用 fake 后端与 fake 时钟覆盖窗口内复用、超时新建、两个用户隔离、Redis 报错降级、并发首次请求收敛，不使用 sleep。
- [x] 3.2 实现空闲会话 ID 生成（`auto-idle-<userID>-<unix>-<random>`）与进程内状态上限/过期清理；测试断言用户 ID ≤0 时返回空、ID 长度 ≤200、不同用户不共享、超过上限时不会无限增长。

## 4. 根 span 与 generation 接入

- [x] 4.1 扩展 `RootSpanStart`/`RootSpan`：接收 User-Agent，记录 `sessionLocked`、`userID`、`userAgent`；新增 `SetSessionID`（显式头已存在时不再覆盖）与 `SetUser`；`StartGeneration` 复制会话、用户与 UA。用内存 exporter 测试合法头、非法头锁定、自动会话追加、generation 与重试一致。
- [x] 4.2 在 `controller/relay.go` 根创建时传 User-Agent 与头候选，在 `GenRelayInfo` 后调用 `SetUser` 与自动会话解析；测试覆盖 `auto` 指纹、`auto` 无文本回退空闲、`idle` 不读内容、`header` 不变、非法显式头抑制自动、追踪禁用时不访问会话状态。

## 5. 用户与客户端属性

- [x] 5.1 增加 `langfuse.user.id` 与 `metadata.user_agent` 属性：用户 ID >0 时写入，UA 去控制字符、trim、UTF-8 安全截断到 200 字节、空值省略；测试断言根与 generation 值一致、42 用户 ID、超长/控制字符 UA、缺失 UA 不写空属性，且不含请求正文或认证信息。

## 6. 文档

- [x] 6.1 在 `docs/langfuse-cloud-tracing.md` 增加自动会话章节：优先级图、`auto/idle/header` 适用场景、指纹输入与 4096 字节截断、空闲窗口与 Redis/多实例边界、隐私与密钥轮换影响、如何用 `user.id`/`user_agent` 识别客户端；对照实现核对每条描述。
- [x] 6.2 更新现有会话章节与回滚说明，明确 `LANGFUSE_SESSION_STRATEGY=header` 可恢复旧行为；核对文档中的环境变量示例与 `.env.example`、compose 一致。

## 7. 集成验证

- [x] 7.1 扩展 OTLP 集成测试，解码导出 payload，断言根与 generation 的 `langfuse.session.id`、`langfuse.user.id`、`metadata.user_agent` 值正确且 UA 不超界；运行 `go test ./pkg/observability/...` 通过。
- [x] 7.2 运行 `go test ./controller/... ./relay/...`、根模块 `go build ./...` 与 `cd relaykit && GOWORK=off go build ./...`，确认既有追踪、计费、relay 与 relaykit 独立构建无回归。
- [x] 7.3 执行 `openspec validate auto-group-langfuse-sessions --strict` 通过，并核对 spec、design、tasks 与实现边界一致。
- [ ] 7.4 在目标实例部署后验证：同一用户、相同首条消息的多轮请求归入同一会话；不同开场白归入不同会话；无头请求不再全部进入 `(none)`；切到 `idle` 后同一用户窗口内请求同会话。同时确认导出 payload 不含首条消息原文。真实实例不可用时保持本项未完成，不用离线 fixture 代替验收。
