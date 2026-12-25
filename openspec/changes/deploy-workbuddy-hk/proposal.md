# Proposal

## Why
香港 New API 跨境访问腾讯云 WorkBuddy。先独立部署香港实例，验证延迟和容量后再决定切换。

## What Changes
- 在 deploy/hongkong 增加独立安装、更新、检查和回滚流程。
- 复用 Caddy 提供 hk-workbuddy2api.litemall.asia HTTPS 入口，保留原站点。
- 不迁移腾讯云数据，不修改 45 号渠道。

## Capabilities
### New Capabilities
- `workbuddy-hk`：可独立验证和撤回的香港 WorkBuddy2API 服务。

### Modified Capabilities

## Impact
仅涉及香港 Docker、Caddy 和部署文档，不改业务代码或共享数据库。
