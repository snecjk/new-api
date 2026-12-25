# Design

## Context
用户已添加 Cloudflare A 记录 hk-workbuddy2api.litemall.asia → 47.76.143.111（DNS only，TTL Auto）。香港为 2 核 2 GB，共用现有 Caddy。deploy-domain.sh 当前会重写整个 Caddyfile。

## Goals / Non-Goals
**Goals:** 新域名独立试运行，验证容量和接口兼容性。
**Non-Goals:** 不改 DNS、杭州、腾讯云、账号池或 45 号渠道，不自动切流。

## Decisions
- 在 new-api/deploy/hongkong 管理运维文件。使用 workbuddy2api-panel 固定版本，在本地按目标架构构建并校验镜像摘要，不在香港编译。
- 初始限制 1 核、512 MiB，独立挂载 /app/config.json、/app/auths、/app/data；凭据在目标机提供，不入库。Caddy 通过共享 Docker 网络连接 workbuddy-hk:7863，不映射公网端口。
- 核实 DNS 和现有 Caddy 挂载，备份后增量维护站点，校验后热加载。原域名部署脚本也须保留新增站点。管理入口限制来源并要求认证。
- 验证后另行审批切换：只有鉴权、模型映射及 API 路径兼容，才可仅改 45 号渠道基础地址；两节点共享配置，回退恢复旧地址。

## Risks / Trade-offs
- 长上下文可能导致内存不足；低并发验证，出现 OOM 或原站异常立即回退。
- 新入口不消除跨境数据库访问。用相同模型和输入对比首字延迟，不预设改善。
