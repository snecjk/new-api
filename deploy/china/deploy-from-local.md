# 从本地部署与更新（源码包方式）

在**本地 Mac** 打包当前分支源码，上传到服务器，在服务器本机 `docker build`，再用
**旧容器的原始配置**重建 `new-api`，最后重启 caddy。适用于服务器连不上 GitHub、
或希望部署「本地当前代码」而不是远端分支的场景。

配套脚本：[`deploy-from-local.sh`](deploy-from-local.sh)

> 与 [`deploy-newapi.sh`](deploy-newapi.sh) 的区别：后者在服务器上 `git clone/fetch`
> fork 的 `main`，部署的是**远端分支**；本脚本上传的是**你本地工作区**，可以部署
> 未推送的提交，也适用于 GitHub 不可达的服务器。二者重建方式一致，都只动 `new-api`。

## 拓扑

```text
本地 Mac（仓库根目录）
  │  ① tar 打包（排除 .git/.env*/node_modules…）
  ▼
scp ──▶ 服务器 ~/new-api-src.tar.gz
  │  ② 解压到 ~/new-api-src
  ▼
服务器 docker build ──▶ new-api-custom:<sha>[-dirty]
  │  ③ 导出旧容器配置快照（env/端口/挂载/cmd）
  ▼
docker rm -f new-api → docker run（回放快照）──▶ /data/new-api/{data,logs}
  │  ④ 健康检查 → docker restart caddy
  ▼
公网 https://<域名>/api/status
```

- 只重建 `new-api`；`mysql8`、`redis6`、`caddy` 及业务容器保持运行。
- 数据在 `/data/new-api/{data,logs}` 与远端 MySQL/Redis，重建容器不丢数据。

## 为什么不用「默认 docker run 参数」

直接 `docker run` 一套写死的参数会丢掉现有容器的 `LANGFUSE_*` 等环境变量、端口映射和挂载，
导致追踪断掉或公网入口消失。本脚本的做法是：

1. `docker inspect new-api` 导出 `.Config.Env` → `--env-file`（不把密钥写进命令行）；
2. 导出 `RestartPolicy` / `NetworkMode` / `PortBindings` / `Mounts` / `Config.Cmd` → 回放为 `docker run` 参数；
3. 先构建成功再 `docker rm -f`，构建失败时旧容器不受影响。

## 用法

在本地仓库根目录执行：

```sh
# 部署当前分支（默认目标 杭州 121.41.113.239，用户 root）
bash deploy/china/deploy-from-local.sh deploy

# 部署到香港从节点（源码上传方式，容器配置按原容器重建）
SSH_HOST=47.76.143.111 bash deploy/china/deploy-from-local.sh deploy

# 部署当前分支到默认目标
bash deploy/china/deploy-from-local.sh deploy

# 只看状态 / 日志 / 镜像
bash deploy/china/deploy-from-local.sh status
bash deploy/china/deploy-from-local.sh logs
bash deploy/china/deploy-from-local.sh images

# 回滚到上一次 deploy 之前的镜像与配置
bash deploy/china/deploy-from-local.sh rollback
# 指定某份快照
bash deploy/china/deploy-from-local.sh rollback /data/new-api/image-updates/20261205T090000Z
```

`deploy` 做的事：

| 步骤 | 动作 |
|------|------|
| 1 | `git rev-parse --short HEAD` 生成镜像 tag；工作区有未提交改动时加 `-dirty` |
| 2 | `tar` 打包仓库（排除 `.git`、`.env*`、`node_modules`、`web/dist`、`deploy`、`docs` 等） |
| 3 | `ssh 'cat > 远端包'` 上传源码包 |
| 4 | 远端解压到 `~/new-api-src`（默认），校验 `Dockerfile`/`go.mod` |
| 5 | 导出旧容器配置到 `/data/new-api/image-updates/<UTC时间>/` |
| 6 | `docker build --build-arg GOPROXY=... -t new-api-custom:<sha>` |
| 7 | 按快照重建容器，健康检查 `/api/status`，`docker restart caddy` |

## 可配置项

均支持环境变量覆盖：

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `SSH_USER` | `root` | SSH 用户 |
| `SSH_HOST` | `121.41.113.239` | 服务器地址（杭州主节点；香港从节点为 `47.76.143.111`） |
| `SSH_PORT` | `22` | SSH 端口 |
| `SSH_PASSWORD` | 空 | 仅密码登录时用；建议改用密钥 |
| `SSH_PROXY` | 空 | `ProxyCommand`，跨境线路被挡时用，例如 `nc -X 5 -x 127.0.0.1:7897 %h %p` |
| `IMAGE_REPO` | `new-api-custom` | 镜像仓库名，tag 为 `<sha>[-dirty]` |
| `CONTAINER` | `new-api` | 容器名 |
| `CADDY_CONTAINER` | `caddy` | 重建后需重启的反代容器，不存在则跳过 |
| `REMOTE_SRC_DIR` | `$HOME/new-api-src` | 远端解压目录 |
| `BACKUP_BASE` | `/data/new-api/image-updates` | 配置快照根目录 |
| `GOPROXY` | `https://goproxy.cn,direct` | 构建用 Go 代理 |
| `VERIFY_DOMAIN` | 空 | 设置后额外 curl 一次 `https://<域名>/api/status` |

示例：

```sh
# 目标换成日本节点，走本地代理
SSH_USER=root SSH_HOST=38.226.195.219 SSH_PORT=10009 \
SSH_PROXY='nc -X 5 -x 127.0.0.1:7897 %h %p' \
VERIFY_DOMAIN=019fbc8cdaf070d99719a571e184014b.ap-northeast-1.a8g1v3.xyz \
bash deploy/china/deploy-from-local.sh deploy

# 密码登录（不推荐）
SSH_PASSWORD='***' bash deploy/china/deploy-from-local.sh deploy
```

## 验证

```sh
# 脚本内部已做：等待 /api/status 返回 success 并重启 caddy
bash deploy/china/deploy-from-local.sh status

# 手动确认
ssh root@121.41.113.239 \
  'docker ps --format "{{.Names}}\t{{.Image}}\t{{.Status}}"; \
   docker exec new-api wget -qO- http://localhost:3000/api/status | head -c 120'
```

## 回滚

每次 deploy 都会把旧容器的镜像 id 与完整运行参数存到 `BACKUP_BASE/<UTC时间>/`：

```
image      # 旧镜像完整 id
env        # 旧容器环境变量（600，含密钥，用完可删）
runargs    # --name/--restart/--network/-p/-v/--env-file
cmd        # 旧容器启动参数
inspect.json
```

`rollback` 默认取最新一份快照，用其中的旧镜像与参数重建；旧镜像只要还留在服务器上即可回滚。

```sh
bash deploy/china/deploy-from-local.sh rollback
```

> 快照里的 `env` 含数据库/Redis/Langfuse 密钥，权限为 600。确认新版本稳定后可以清理旧快照：
> `sudo rm -rf /data/new-api/image-updates/<旧时间戳>`

## 常见问题

| 现象 | 处理 |
|------|------|
| `无法访问 docker` | SSH 用户不在 docker 组；脚本会尝试 `sudo -n docker`，仍失败则加 `SSH_USER=root` 或配置免密 sudo |
| 跨境 SSH 超时 | 设 `SSH_PROXY` 走本地代理；或改用密钥 + 服务器侧安全组放行 |
| `docker build` 失败 | 旧容器不动，线上不受影响。看远端构建日志；国内网络可改 `GOPROXY` |
| 重建后 502 | caddy 缓存了旧容器 IP；脚本已自动 `docker restart caddy`，若手动操作过需再执行一次 |
| 公网验证失败但容器健康 | 检查域名解析、caddy 证书、安全组 80/443 |
| 首次部署（容器还不存在） | 本脚本依赖旧容器导出配置；首次请用 [`deploy-newapi.sh`](deploy-newapi.sh) `start` |

## 与其它部署方式的关系

| 方式 | 部署内容 | 需要服务器连 GitHub | 文档 |
|------|----------|--------------------|------|
| `deploy-newapi.sh` | fork `main` 分支 | 是 | [`deploy-newapi.md`](deploy-newapi.md) |
| `deploy-from-local.sh` | 本地工作区代码 | 否 | 本文 |
| `build-image.md` 手动流程 | 手动上传源码包 + 手动建镜像 | 否 | [`build-image.md`](build-image.md) |
| `docs/installation/local-docker.md` | 本地 Mac 验证（连远端 DB/Redis） | 否 | [`local-docker.md`](../../docs/installation/local-docker.md) |
