# 本地 Docker 构建与运行

本文说明如何用仓库内的 `Dockerfile.localtest` 构建本地镜像，并加载仓库根目录的 `.env.local` 运行 new-api 容器。适用于本地开发、功能验证与测试环境，不适用于生产部署。

## 前置条件

- Docker 24.0 及以上（使用 BuildKit）。
- 仓库根目录存在 `.env.local`。
- `.env.local` 中 `SQL_DSN`、`REDIS_CONN_STRING` 指向的实例可从容器访问。
- 本文以仓库路径 `/Users/mac/Documents/code/new-api` 为例，按实际路径替换。

本方案依赖外部 MySQL/Redis，不需要在本机额外启动数据库容器。

## 环境配置

new-api 启动时执行 `godotenv.Load(".env")`，容器 `WORKDIR` 为 `/data`，因此容器实际读取 `/data/.env`。本方案将宿主机的 `.env.local` 以只读方式挂载为 `/data/.env`，由 `godotenv` 解析，避免 `docker run --env-file` 对引号的处理差异。

`.env.local` 中的关键变量：

| 变量 | 说明 |
|------|------|
| `PORT` | 容器内监听端口，示例为 `3002` |
| `SQL_DSN` | 主数据库连接串 |
| `REDIS_CONN_STRING` | Redis 连接串 |
| `SESSION_COOKIE_SECURE` | 本地 HTTP 环境设为 `false` |
| `LANGFUSE_*` | Langfuse 追踪配置，未启用可忽略 |

`.env.local` 含敏感信息，禁止提交到版本库，也不要写入镜像。

## 构建镜像

```sh
cd /Users/mac/Documents/code/new-api

docker build \
  -f Dockerfile.localtest \
  -t new-api:local \
  .
```

- `Dockerfile.localtest` 与主 `Dockerfile` 构建流程一致，仅基础镜像使用 tag 而非 digest，便于使用镜像加速。
- 默认按当前宿主机架构构建；如需指定架构，追加 `--platform linux/amd64` 或 `--platform linux/arm64`。
- 构建会先编译前端（`bun run build`），再编译 Go 二进制，首次构建耗时较长。

## 启动容器

```sh
docker run -d \
  --name new-api-local \
  --restart unless-stopped \
  -p 3002:3002 \
  -v /Users/mac/Documents/code/new-api/.env.local:/data/.env:ro \
  -v new-api-data:/data \
  new-api:local
```

| 参数 | 说明 |
|------|------|
| `--name new-api-local` | 容器名，后续运维命令以此为准 |
| `--restart unless-stopped` | 异常退出或 Docker 重启后自动拉起 |
| `-p 3002:3002` | 宿主机端口:容器端口，必须与 `PORT` 一致 |
| `-v .../.env.local:/data/.env:ro` | 只读挂载环境文件 |
| `-v new-api-data:/data` | 持久化运行目录与日志（默认日志目录为 `/data/logs`） |

启动后访问 `http://localhost:3002`。

## 验证

```sh
# 容器状态
docker ps --filter name=new-api-local

# 健康检查
curl -fsS http://localhost:3002/api/status

# 启动日志
docker logs -f new-api-local
```

`/api/status` 返回 `"success": true` 即表示服务已就绪。

## 日常运维

```sh
# 查看日志
docker logs -f --tail 200 new-api-local

# 停止
docker stop new-api-local

# 启动
docker start new-api-local

# 删除容器（保留数据卷）
docker rm -f new-api-local

# 删除数据卷（谨慎：会清空 /data 数据）
docker volume rm new-api-data
```

代码变更后重新构建并重建容器：

```sh
cd /Users/mac/Documents/code/new-api

docker build -f Dockerfile.localtest -t new-api:local .
docker rm -f new-api-local
docker run -d \
  --name new-api-local \
  --restart unless-stopped \
  -p 3002:3002 \
  -v /Users/mac/Documents/code/new-api/.env.local:/data/.env:ro \
  -v new-api-data:/data \
  new-api:local
```

## 常见问题

### 页面无法访问

- 检查 `PORT` 与 `-p` 映射是否一致，例如 `PORT=3002` 对应 `-p 3002:3002`。
- 检查容器是否运行：`docker ps -a --filter name=new-api-local`。
- 查看日志：`docker logs --tail 200 new-api-local`。

### 数据库连接失败

- 确认 `SQL_DSN` 中的地址、端口、账号、密码正确。
- 确认容器所在网络可以访问该数据库（远程数据库需放通来源 IP）。
- 首次启动会执行 `AutoMigrate`，请确认连接的是测试库，避免误迁移生产库。

### 环境变量未生效

- 确认挂载路径为 `/data/.env`，且容器 `WORKDIR` 为 `/data`。
- 使用 `docker exec new-api-local env | grep PORT` 检查变量是否已加载。
- 若改用 `--env-file`，注意带引号的值可能被原样传入，建议优先使用文件挂载方式。

### Apple Silicon 架构问题

- `Dockerfile.localtest` 使用 `TARGETARCH` 构建对应架构二进制。
- 若出现 `exec format error`，使用 `--platform linux/arm64` 重新构建，或确保构建时 BuildKit 正常传入 `TARGETARCH`。

### 为什么不直接使用 docker-compose.yml

仓库默认的 `docker-compose.yml` 会启动内置 MySQL/Redis，并在 `environment` 中硬编码 `SQL_DSN`、`REDIS_CONN_STRING`，会覆盖 `.env.local` 的配置。因此本地使用 `.env.local` 时，建议使用本文的 `docker run` 或附录 A 的独立 compose 文件。

## 安全注意事项

1. `.env.local` 不得提交到版本库。
2. 当前 `.dockerignore` 未排除 `.env*`，构建上下文会包含该文件（最终镜像不包含）；建议增加 `.env*`。
3. 生产环境不要使用本文的 `SESSION_COOKIE_SECURE=false` 配置。

## 附录 A：等价 docker-compose.local.yml

在仓库根目录新建 `docker-compose.local.yml`：

```yaml
services:
  new-api:
    build:
      context: .
      dockerfile: Dockerfile.localtest
    image: new-api:local
    container_name: new-api-local
    restart: unless-stopped
    ports:
      - "3002:3002"
    volumes:
      - ./.env.local:/data/.env:ro
      - new-api-data:/data

volumes:
  new-api-data:
```

```sh
cd /Users/mac/Documents/code/new-api

# 构建并启动
docker compose -f docker-compose.local.yml up -d --build

# 查看日志
docker compose -f docker-compose.local.yml logs -f

# 停止并删除容器
docker compose -f docker-compose.local.yml down

# 停止并删除容器与数据卷
docker compose -f docker-compose.local.yml down -v
```

## 附录 B：使用官方镜像（不含本地代码改动）

```sh
docker pull calciumion/new-api:latest

docker run -d \
  --name new-api-local \
  --restart unless-stopped \
  -p 3002:3002 \
  -v /Users/mac/Documents/code/new-api/.env.local:/data/.env:ro \
  -v new-api-data:/data \
  calciumion/new-api:latest
```
