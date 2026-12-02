# Tasks

## 1. 配置

- [ ] 1.1 `config.go`：`DefaultExportTimeoutSec` 改为 30，新增 `DefaultGzip=true`、`DefaultExportBatchSize=32` 及对应 `Config` 字段；`LoadFromEnv` 读取 `LANGFUSE_GZIP`、`LANGFUSE_EXPORT_BATCH_SIZE`，`Validate` 校验批次 1–512。验证：`go test ./pkg/observability -run 'TestLoadFromEnvDefaults|TestConfigValidate'`。
- [ ] 1.2 补充默认值、环境覆盖与非法值测试。验证：同上测试通过。

## 2. 导出器

- [ ] 2.1 `exporter.go`：压缩只看 `cfg.Gzip`；批次取 `cfg.ExportBatchSize`，`queueSize=max(512,2*batch)`，排队字节上限不变。验证：`go test ./pkg/observability`。
- [ ] 2.2 测试：小正文默认带 `Content-Encoding: gzip`，`LANGFUSE_GZIP=false` 时不压缩，5 span/批次 2 至少产生 3 次请求；既有百万 token、超时与 shutdown 用例仍通过。

## 3. 文档与示例

- [ ] 3.1 `.env.example`、`docker-compose.yml`、`docs/langfuse-cloud-tracing.md`：新增两个变量，超时默认改为 30，注明慢链路建议与“压缩不改变正文”。验证：grep 输出与代码默认值一致，`docker compose config` 可解析。

## 4. 验证

- [ ] 4.1 `gofmt -l pkg/observability` 为空，`go vet ./pkg/observability/...`、`go test ./pkg/observability/...` 通过。
- [ ] 4.2 Funnel 部署设置新默认值后观察约 30 分钟：上传中断趋近 0、每小时入库量稳定；抽查同一条 trace 的 input/output 与部署前一致。
