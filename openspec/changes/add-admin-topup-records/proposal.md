# Proposal

## Why
管理员目前需进入个人钱包才能查看全站充值，入口和数据范围容易混淆。

## What Changes
- 在管理员「用户」与「兑换码」之间新增「充值记录」独立页面。
- 展示所有用户的充值订单，支持按订单号搜索、分页、刷新和查看详情。
- 保持钱包现有行为；新页面只读，不新增补单或余额操作。

## Capabilities
### New Capabilities
- `admin-topup-records`：管理员查询全站充值明细。

### Modified Capabilities

## Impact
新增全站统计卡片、状态和创建日期筛选。扩展管理员查询接口并新增统计接口，不改支付流程和数据库。
