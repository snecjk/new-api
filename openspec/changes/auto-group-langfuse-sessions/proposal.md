# Proposal

## Why

已上线的会话分组只认请求头（`langfuse-session-id` / `X-Session-Id`）。运营方只提供模型 API、不控制客户端，因此只有少数自带该头的客户端能进入 Langfuse Sessions：部署后 30 分钟内 1236 个 trace 没有会话，19 个 trace 全部来自同一个固定头值。需要在调用方不配合的情况下，也能把同一段对话的多个请求自动归入同一会话，并能在 Langfuse 中识别调用方。

## What Changes

- 保留显式请求头优先，行为不变：有效头原样使用；头存在但非法时仍然丢弃，不静默回退到自动分组。
- 新增无头自动会话策略，用 `LANGFUSE_SESSION_STRATEGY` 控制：
  - `auto`（默认）：先按首条用户消息指纹（A）分组；请求中没有可提取的用户消息时，回退到按用户活动间隔（B）。
  - `idle`：只按用户活动间隔（B）分组，适配只发送最新一条消息、没有稳定首条消息的客户端。
  - `header`：恢复当前行为，只认显式头。
- A（指纹）：对「已鉴权用户 ID + 请求体 `user` 字段（若有）+ 首条用户消息文本（有界）」做 HMAC-SHA256，输出固定长度的 `auto-<hex>` 作为会话 ID。同一段对话每轮的首条用户消息不变，因此各轮自动同会话；只上传摘要，不上传原文。HMAC 密钥取自部署的 `LANGFUSE_SECRET_KEY`，不新增密钥配置。
- B（活动间隔）：同一用户的相邻请求间隔小于 `LANGFUSE_SESSION_IDLE_MINUTES`（默认 30，范围 1–1440）时复用同一会话 ID，超时开新会话。优先使用 Redis 共享状态；Redis 不可用时退化为进程内状态，此时重启或多实例可能拆分会话。
- 新增 `langfuse.user.id` = 网关用户 ID，并在根与 generation 上写入受限长度、去除控制字符的 `metadata.user_agent`，用于在 Langfuse 中识别客户端来源。
- 自动会话仅在当前受支持的文本追踪协议（OpenAI Chat Completions、Responses、Claude Messages、Gemini 文本生成）上生效；embedding、图片、音频、rerank、任务与 Realtime 不产生自动会话。
- 更新接入文档，说明策略选择、指纹与活动间隔的边界、状态依赖和隐私影响。

不在本次范围：解析 `previous_response_id` 链、使用 `prompt_cache_key`/`conversation` 作为会话来源、把原始用户消息或 User-Agent 全文之外的内容导出、改变采样/正文捕获/计费/导出隔离。显式头与自动分组都不改变现有 trace、generation 和 usage 语义。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `relay-observability`: 新增「无头时自动生成会话标识」要求，包括指纹优先/活动间隔回退三种策略、显式头优先级、用户归属与受限 User-Agent 元数据、Redis/进程内状态与多实例边界，以及不导出原始消息正文的隐私约束。

## Impact

- 代码：`pkg/observability`（策略配置、指纹计算、活动间隔会话、属性写入）、`controller/relay.go`（在请求解析后、首个 generation 前解析会话）、`relay/common`（按协议提取首条用户消息的最小快照）；可能复用 `common` 现有 Redis 与缓存设施。
- 配置：新增 `LANGFUSE_SESSION_STRATEGY`、`LANGFUSE_SESSION_IDLE_MINUTES`；`.env.example`、compose 与追踪文档同步。无数据库结构变更。
- 测试：指纹稳定性/边界、显式头优先级、非法头不回退、两种策略、Redis 与进程内状态、用户/UA 属性、OTLP 导出。
- `relaykit/` 公共 API、计费、前端与数据库不变。
