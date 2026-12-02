# Design

## Context

- 现状（`pkg/observability/config.go`、`exporter.go`）：导出超时默认 5 秒（范围 1–30）；批次硬编码 64、队列 512；仅当正文预算 >1 MiB 时 gzip；HTTP client 与 OTLP 重试共用该超时。
- 现场：默认配置下经公网 Funnel 上传 2 MB 约 3.2 秒（<1 MB/s）；本地 Langfuse 一天 608 次上传中断（约 251 MB），高峰每小时 2000–2500 条 events，故障时段仅 74–163 条/小时。
- 动机见 `proposal.md`。

## Goals / Non-Goals

**Goals:** 默认配置即可在公网 Funnel、跨 NAT 慢链路上完成上传；压缩与批次可调；不改变正文内容与隐私默认值。

**Non-Goals:** 不改 HTTPS origin/Funnel 接入、鉴权与 TLS 校验；不引入 gRPC 或服务端改动；不降低 `LANGFUSE_MAX_CONTENT_BYTES`；不合并 span 间重复的输入文本。

## Decisions

1. **默认导出超时 30 秒**：覆盖数 MiB 请求在 <1 MB/s 链路上的传输，同时限制故障端点占用；范围保持 1–30。仅增加重试次数无效，因为重试预算同样受该超时约束。
2. **gzip 默认开启**：新增 `LANGFUSE_GZIP`（默认 `true`），压缩选择只取决于该开关，不再依赖 `MaxContentBytes > 1 MiB`。替代方案是把正文预算调到 >1 MiB 触发现有 gzip，但会顺带放大捕获与内存上限；降低正文预算会截断内容，明确排除。
3. **批次默认 32**：新增 `LANGFUSE_EXPORT_BATCH_SIZE`（默认 32，范围 1–512），`queueSize = max(512, 2*batch)`；单次失败最多影响 32 个 span。相比仅开 gzip 保留 64，损失减半；相比 16，请求数与开销更合理。
4. **保持 Funnel 与正文不变**：`LANGFUSE_BASE_URL`、鉴权头、TLS 与独立 transport 不变；`LANGFUSE_MAX_CONTENT_BYTES` 不调整。gzip 为无损编码，服务端解压后内容与部署前一致，不引入截断。
5. **诊断沿用现有分类**：超时由 `ingestionTransport` 归类为 `timeout` 并限频输出，无需新增字段。

## Risks / Trade-offs

- gzip 增加少量 CPU；可用 `LANGFUSE_GZIP=false` 关闭。
- 超时变长会延长故障时在途 span 的占用；队列仍按 span 数与排队字节非阻塞丢弃。
- 批次变小增加请求数；可通过 `LANGFUSE_EXPORT_BATCH_SIZE` 调回。
- 默认值变化影响未显式配置的部署；显式值优先，回滚只需恢复环境变量并重启。

## Migration Plan

1. 发布后，未设置新变量的部署自动获得 30 秒超时、gzip 与 32 span 批次；无数据库或前端改动。
2. 本例的 Funnel 部署显式设置 `LANGFUSE_EXPORT_TIMEOUT_SECONDS=30`、`LANGFUSE_GZIP=true`、`LANGFUSE_EXPORT_BATCH_SIZE=32`，正文配置保持原值。
3. 重启后观察 Langfuse 侧 `Failed to read request body` 趋近 0、`events_full` 每小时入库量稳定；new-api 侧观察 `langfuse telemetry: export_failed/timeout`。
4. 回滚：恢复原环境变量并重启，无需数据迁移。

## Open Questions

无。
