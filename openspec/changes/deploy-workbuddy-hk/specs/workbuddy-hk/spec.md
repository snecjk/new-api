# Spec Delta

## Purpose
香港节点提供独立的 WorkBuddy2API 测试入口，使管理员能够在不迁移腾讯云数据、不切换生产流量的情况下，验证接口兼容性与资源占用。

## ADDED Requirements

### Requirement: 独立运行
香港实例 SHALL 使用独立配置、账号目录及数据卷，不修改腾讯云实例或共享渠道。

#### Scenario: 首次启动及更新
- **WHEN** 首次部署或重建香港容器
- **THEN** 持久化配置不丢失，45 号渠道地址不变，原 New API 仍可用

### Requirement: HTTPS 访问
系统 SHALL 通过 hk-workbuddy2api.litemall.asia 提供可信 HTTPS，保护管理及模型接口，不公开应用端口。

#### Scenario: 独立验证
- **WHEN** 使用新域名访问服务
- **THEN** 未授权调用被拒绝，授权测试可列出模型并验证流式响应，hk.litemall.asia 正常

### Requirement: 安全回退
部署流程 SHALL 在校验失败时保留原站点并支持还原。

#### Scenario: 配置冲突或健康检查失败
- **WHEN** 发现域名冲突、配置无效或更新失败
- **THEN** 停止发布，保留或恢复上一可用配置和镜像，首次部署只撤销新增资源
