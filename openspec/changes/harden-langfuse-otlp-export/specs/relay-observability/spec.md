## ADDED Requirements

### Requirement: Slow-link export sizing and isolation
系统 SHALL 为 OTLP 导出提供足以覆盖公网 Funnel、跨 NAT 隧道等慢链路的默认超时，并限制单批 span 数，使一次上传中断只影响有限数量的 observation。默认导出超时 SHALL 为 30 秒；单批 span 上限 SHALL 可通过 `LANGFUSE_EXPORT_BATCH_SIZE` 配置，默认 32，合法范围 1..512。队列准入 SHALL 继续同时受 span 数与排队字节上限约束。

#### Scenario: Large batch on a slow HTTPS link
- **WHEN** 正文捕获使单批请求体达到数 MiB，实例经公网 Funnel 或跨 NAT 隧道访问且上传速率不足 1 MB/s
- **THEN** 导出在默认 30 秒超时内完成或按有界重试规则失败，不因默认 5 秒超时而中断上传
- **AND** 上传中断整批丢弃时可被既有限频诊断观察到，且不影响业务响应或扣费

#### Scenario: Configurable batch size
- **WHEN** 操作者设置 `LANGFUSE_EXPORT_BATCH_SIZE`
- **THEN** 单个导出请求最多携带该数量的 span，队列准入仍受 span 数与排队字节双重上限约束
- **AND** 未设置该变量的部署自动采用默认 32，小于原有 64 span 的批次上限

#### Scenario: Invalid batch size
- **WHEN** `LANGFUSE_EXPORT_BATCH_SIZE` 不是 1..512 内的整数
- **THEN** 与现有非法配置一致，追踪安全降级关闭并输出受限诊断，不阻断网关启动

### Requirement: Configurable OTLP compression
系统 SHALL 默认对 OTLP 请求体使用 gzip，使压缩行为不依赖正文预算是否超过 1 MiB，并提供 `LANGFUSE_GZIP`（默认 `true`）显式关闭。压缩 SHALL 只改变传输编码，不改变 observation 属性、正文捕获上限或截断标记。

#### Scenario: Compression without content loss
- **WHEN** 操作者启用正文捕获并导出 observation
- **THEN** 请求体使用 gzip 传输，服务端解压后的 input/output 与 `LANGFUSE_MAX_CONTENT_BYTES` 预算内捕获内容一致
- **AND** 不引入额外截断，不修改正文捕获边界或隐私默认值

#### Scenario: Compression disabled
- **WHEN** 操作者设置 `LANGFUSE_GZIP=false`
- **THEN** 导出请求不带 `Content-Encoding: gzip`，span 内容保持完整，超时与批次配置继续生效
