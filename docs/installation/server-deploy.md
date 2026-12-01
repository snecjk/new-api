# 服务器部署与更新（仅 new-api）

适用于已运行 `new-api` + `mysql8` + `redis6` + `caddy` 的服务器。只更新 new-api 容器，不修改、不重启 mysql8、redis6、caddy 以外的其他服务。

## 拓扑

```text
caddy (80/443) ── newapi-net ──▶ new-api:3000 ──▶ mysql8 / redis6
```

- 共享网络：`newapi-net`
- new-api 容器：`new-api`，镜像 `new-api-custom:<short-sha>`
- 数据卷：`/data/new-api/data:/data`、`/data/new-api/logs:/app/logs`
- 其他容器：`mysql8`、`redis6`、`caddy` 及业务容器保持原样

## 1. 本地打包源码

在仓库根目录执行。必须排除 `.env*`、编译产物和依赖目录：

```sh
cd /Users/mac/Documents/code/new-api
SHA=$(git rev-parse --short HEAD)

tar -czf "/tmp/new-api-src-$SHA.tar.gz" \
  --exclude='./.git' --exclude='./.claude' --exclude='./.agents' --exclude='./.github' \
  --exclude='./web/node_modules' --exclude='./web/dist' --exclude='./node_modules' \
  --exclude='./.env' --exclude='./.env.*' --exclude='./data' --exclude='./logs' \
  --exclude='./.local-tests' --exclude='./SESSION_SUMMARY.md' \
  --exclude='./deploy' --exclude='./docs' --exclude='./openspec' --exclude='./electron' \
  --exclude='./new-api' --exclude='*.exe' --exclude='*.log' \
  -C . .
```

## 2. 上传并解压

```sh
scp "/tmp/new-api-src-$SHA.tar.gz" <SSH_USER>@<SERVER_IP>:~/

ssh <SSH_USER>@<SERVER_IP> '
  rm -rf ~/new-api-src && mkdir -p ~/new-api-src &&
  tar -xzf ~/new-api-src-$SHA.tar.gz -C ~/new-api-src &&
  test -f ~/new-api-src/Dockerfile && echo extract-ok
'
```

## 3. 构建镜像

```sh
ssh <SSH_USER>@<SERVER_IP> '
  sudo docker build \
    --build-arg GOPROXY=https://goproxy.cn,direct \
    -t new-api-custom:<short-sha> \
    ~/new-api-src
'
```

构建失败时旧容器不受影响。

## 4. 重建 new-api（保留现有运行配置）

不能直接使用默认 `docker run` 参数重建，否则会丢失当前容器的 `LANGFUSE_*` 等环境变量。先导出当前环境，再用同一份配置重建：

```sh
ssh <SSH_USER>@<SERVER_IP> '
  set -e
  # 导出当前容器环境（含密钥，文件权限 600）
  docker inspect new-api --format '{{range .Config.Env}}{{println .}}{{end}}' > ~/.newapi.env
  chmod 600 ~/.newapi.env

  # 只删除并重建 new-api
  docker rm -f new-api
  docker run -d --name new-api \
    --restart always \
    --network newapi-net \
    --env-file ~/.newapi.env \
    -v /data/new-api/data:/data \
    -v /data/new-api/logs:/app/logs \
    new-api-custom:<short-sha> \
    --log-dir /app/logs

  rm -f ~/.newapi.env
'
```

说明：

- `--network newapi-net`、两个数据卷、`--restart always`、`--log-dir /app/logs` 必须与旧容器一致。
- 旧容器删除后数据卷保留，`/data/new-api` 不受影响。
- `mysql8`、`redis6` 不会被停止或修改。

## 5. 等待就绪并刷新 Caddy

```sh
ssh <SSH_USER>@<SERVER_IP> '
  for i in $(seq 1 60); do
    docker exec new-api wget -qO- http://localhost:3000/api/status 2>/dev/null \
      | grep -q "\"success\":true" && break
    sleep 2
  done
  docker restart caddy
'
```

new-api 容器 IP 变化后必须重启 caddy，否则可能 502。

## 6. 验证

```sh
ssh <SSH_USER>@<SERVER_IP> '
  docker ps --format "{{.Names}}\t{{.Image}}\t{{.Status}}"
'

curl -fsS https://<当前域名>/api/status >/dev/null && echo public-ok
```

本次充值倍率功能可检查 `/api/status` 返回中的 `topup_usd_multiplier` 字段。

## 回滚

旧镜像 tag 仍保留时，用旧镜像按第 4 步同样的方式重建：

```sh
ssh <SSH_USER>@<SERVER_IP> '
  docker inspect new-api --format "{{range .Config.Env}}{{println .}}{{end}}" > ~/.newapi.env
  chmod 600 ~/.newapi.env
  docker rm -f new-api
  docker run -d --name new-api \
    --restart always --network newapi-net \
    --env-file ~/.newapi.env \
    -v /data/new-api/data:/data -v /data/new-api/logs:/app/logs \
    new-api-custom:<旧short-sha> --log-dir /app/logs
  rm -f ~/.newapi.env
  docker restart caddy
'
```

## 注意事项

- 不要执行 `docker compose down`，不要删除 `mysql8`、`redis6`、`caddy` 容器。
- 不要删除 `/data/mysql`、`/data/redis`、`/data/new-api`。
- 源码包不得包含 `.env*`、`SESSION_SUMMARY.md` 等敏感文件。
- 导出的 `~/.newapi.env` 含数据库与 Redis 密钥，用完立即删除。