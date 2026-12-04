# 本机原生开发启动（Go + Bun，不用 Docker）

在本机直接跑 Go 后端 + Rsbuild 前端开发服务器，用于日常开发调试。Docker 方式见 [local-docker.md](local-docker.md)。

## 前置

- Go >= 1.25.1、Bun（`go version`、`bun --version`）
- 仓库根目录 `/Users/mac/Documents/code/new-api`

## 配置

仓库根目录 `.env` 是指向 `.env.local` 的软链，后端启动时自动加载：

| 配置 | 当前值 | 说明 |
|------|--------|------|
| `PORT` | `3002` | 后端端口（3000 被本机 Langfuse Tailscale 容器占用） |
| `SQL_DSN` / `REDIS_CONN_STRING` | 腾讯云 `140.143.183.34` | **与线上共用同一套 MySQL/Redis** |
| `LANGFUSE_*` | 自建 `ccmacbook-pro.tailad0113.ts.net` | 本地请求的 trace 采集 |
| `FRONTEND_BASE_URL` | `http://localhost:5174` | 对应前端 dev server |

`web/.env.local` 里已配置 `VITE_REACT_APP_SERVER_URL=http://127.0.0.1:3002`，前端把 `/api` 代理到后端。

> 共用线上库意味着本地操作会直接读写线上数据。仅做 UI/逻辑调试时建议加 `NODE_TYPE=slave`，避免本机以 master 身份执行定时任务（订阅额度重置、看板聚合等）。
> 需要完全隔离的数据环境：把 `SQL_DSN` / `REDIS_CONN_STRING` 留空，后端自动使用本地 SQLite `one-api.db`。

## 启动

```bash
# 后端（首次或改过 Go 代码后重新编译）
cd /Users/mac/Documents/code/new-api
go build -o /tmp/new-api-local .
/tmp/new-api-local

# 前端（另一个终端）
cd /Users/mac/Documents/code/new-api/web
bun install        # 首次需要
bun run dev -- --host 127.0.0.1 --port 5174
```

验证：`curl http://127.0.0.1:3002/api/status` 返回 200，浏览器打开 <http://localhost:5174>。

## 停止

```bash
pkill -f '/tmp/new-api-local'   # 后端，SIGTERM 正常退出
# 前端在 dev server 终端按 Ctrl+C
```

运行日志：`logs/oneapi-YYYYMMDDHHMMSS.log`。

## 备注

- 只想快速跑一次：`go run main.go`（编译较慢）。
- `make dev-api` / `make dev-web` 是 Docker 开发组合（Postgres+Redis，后端 3000），会与本机 3000 端口冲突，仅在需要容器化验证时使用。
