# Proposal

## Why

经公网 Funnel 上传较慢（实测 2 MB 约 3.2 秒，<1 MB/s），而导出默认 5 秒超时、单批最多 64 个 span 且通常不压缩，上传中途被取消后整批丢弃。本地 Langfuse 一天记录到 608 次上传中断，部分时段入库量降至正常水平的约 5%。

## What Changes

- `LANGFUSE_EXPORT_TIMEOUT_SECONDS` 默认值 5 → 30 秒（范围仍 1–30）。
- 新增 `LANGFUSE_GZIP`（默认 `true`），压缩不再依赖正文预算是否超过 1 MiB。
- 新增 `LANGFUSE_EXPORT_BATCH_SIZE`（默认 `32`，范围 1–512），缩小单次失败的影响面。
- 保持正文上限 `LANGFUSE_MAX_CONTENT_BYTES` 与 Funnel/HTTPS 接入不变；同步更新文档与测试。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `relay-observability`: 增加慢链路导出超时、gzip 与批次上限，不改变正文捕获与隐私默认值。该 capability 尚未归档到 `openspec/specs/`，本变更 delta 以 ADDED 编写，归档顺序无关。

## Impact

- 代码：`pkg/observability/config.go`、`pkg/observability/exporter.go` 及测试。
- 文档：`.env.example`、`docker-compose.yml`、`docs/langfuse-cloud-tracing.md`。
- 仅新增可选环境变量并调整默认值，无数据库或前端改动。
