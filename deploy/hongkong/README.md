# deploy/hongkong — 香港节点部署脚本与文档

在香港服务器（`47.76.143.111`）上把 new-api 以 Docker 容器方式部署起来，复用腾讯云
`140.143.183.34` 上已有的 MySQL 8 / Redis 6 —— 与杭州主节点（`121.41.113.239`）共享同一套数据库与缓存。
香港节点以 **slave** 角色运行，只对外提供 relay 服务并如实计费，不跑迁移/调度/清理任务
（这些由杭州主节点负责；腾讯云那台只运行 MySQL 与 Redis，不部署 new-api）。

## 与 `deploy/overseas/` 的关系

`deploy/overseas/` 是东京节点（Ubuntu 22.04 + 已装 Docker）；本目录是为香港机新写的，
差异来自实际机器环境：

| 项 | 东京（overseas） | 香港（hongkong） |
|---|---|---|
| 系统 | Ubuntu 22.04（apt） | **Alibaba Cloud Linux 3.2104**（RHEL 系，dnf/yum，`$releasever=3`） |
| Docker | 已预装 | 需安装，且自带仓库无 docker-ce → 脚本固定 `releasever=8` 加 docker-ce 源 |
| 内存 | 2 GiB | 2 GiB（1870 MB），**需 4G swap 才能构建镜像** |
| 入口 | 云 HTTP 代理 `443→域名` | 默认直连 `3000`（需安全组放行），可选 `DOMAIN` 切 HTTPS |
| 镜像 tag | `snecjk/new-api:latest` | `new-api-custom:hk-latest` |
| 重建保留 env | 否（会丢 `LANGFUSE_*`） | **默认保留旧容器 env** |

## 文件

| 文件 | 作用 |
|---|---|
| [`install-docker.sh`](install-docker.sh) | 装 Docker CE + compose + git，配置 4G swap |
| [`deploy-newapi.sh`](deploy-newapi.sh) | 部署/更新 new-api（start/stop/restart/status/logs/update） |
| [`deploy-domain.sh`](deploy-domain.sh) | 挂域名 HTTPS：`MODE=direct`（灰云 A 记录 + Caddy）或 `MODE=tunnel`（Cloudflare Tunnel） |

## 一、部署顺序

### 1. 上传脚本

在**本地终端**执行：

```sh
cd /Users/mac/Documents/code/new-api
scp deploy/hongkong/install-docker.sh deploy/hongkong/deploy-newapi.sh root@47.76.143.111:~/
```

### 2. 安装 Docker + swap

```sh
ssh root@47.76.143.111 'bash ~/install-docker.sh'
```

脚本会：创建 4G `/swapfile`（并写 fstab）→ 加 docker-ce 仓库（`releasever=8`）→ 装
Docker CE / compose / buildx → 装 git → `hello-world` 冒烟。

### 3. 部署 new-api

```sh
ssh root@47.76.143.111 'bash ~/deploy-newapi.sh start'
```

首次会克隆 fork 源码到 `/data/new-api/src` 并在本机构建镜像（2G 内存约 10-20 分钟，
走 4G swap），然后启动容器、等待 `/api/status` 就绪。

### 4. 放行入向端口

云控制台安全组放行 **3000/tcp**（来源按需限制）。验证：

```sh
curl -fsS http://47.76.143.111:3000/api/status
```

### 5.（可选）挂域名 HTTPS

详见下面「二、域名与 HTTPS」。

## 二、域名与 HTTPS（hk.litemall.asia）

香港/海外服务器**不需要 ICP 备案**，可以直接用自有域名对外提供访问。两种接法：

### 方案 A：CF 灰云 A 记录直连（推荐，延迟最低）

```
客户端 ──443──▶ 本机 Caddy（Let's Encrypt）──▶ new-api:3000
```

1. Cloudflare DNS 添加 `hk` → `A` → `47.76.143.111`，**代理状态设为「仅 DNS」（灰云）**。
   灰云时 CF 只做解析、不接管流量，因此不存在「CF 回源端口限制」问题，走标准 80/443。
2. 安全组放行 **80/tcp 与 443/tcp**（Let's Encrypt 签发与 HTTPS 访问都要）。
3. 服务器上：

```sh
ssh root@47.76.143.111 'DOMAIN=hk.litemall.asia ACME_EMAIL=you@example.com bash ~/deploy-domain.sh start'
```

脚本会起 Caddy 容器（`newapi-net` 内回源 `new-api:3000`），自动签发 Let's Encrypt 证书。
证书存 `/data/caddy`，重启不丢。

> 若同时要保留 `http://47.76.143.111:3000` 直连，可继续保留 3000 的端口映射；
> 生产建议改成只走 443（`DOMAIN=hk.litemall.asia bash ~/deploy-newapi.sh update`，
> 此模式会强制 `SESSION_COOKIE_SECURE=true` + `SESSION_COOKIE_TRUSTED_URL`）。

### 方案 B：Cloudflare Tunnel（80/443 不通、或不暴露本机 IP）

```
客户端 ──443──▶ CF 边缘 ──隧道(出站)──▶ cloudflared ──▶ new-api:3000
```

1. CF 控制台 Zero Trust → Networks → Tunnels → 建隧道，复制 token。
2. Public Hostname 填 `hk.litemall.asia`，URL 填 **`localhost:3000`**（不要填 80/443）。
   保存后 CF 自动建橙云 CNAME，**不要**再手动加灰云 A 记录。
3. 服务器上：

```sh
ssh root@47.76.143.111 'DOMAIN=hk.litemall.asia MODE=tunnel TOKEN=eyJ... bash ~/deploy-domain.sh start'
# 隧道模式下 new-api 需以 DOMAIN 模式重建（Secure cookie）
ssh root@47.76.143.111 'DOMAIN=hk.litemall.asia bash ~/deploy-newapi.sh update'
```

> Tunnel 模式封掉了本机入向 80/443，安全组可以只留 SSH；代价是每请求多一跳 CF 边缘
> （约 +100~150ms），且有 100 秒单请求上限（超长 prompt 可能被掐断）。

### 选哪个

| | 方案 A 灰云直连 | 方案 B Tunnel |
|---|---|---|
| 延迟 | 最低（客户端直连香港） | +100~150ms（绕 CF 边缘） |
| 暴露本机 IP | 是 | 否 |
| 需要 80/443 入向 | 是 | 否（纯出站） |
| 需要备案 | 否 | 否 |
| 单请求上限 | 无（受自己带宽） | CF 100 秒 |
| 证书 | Let's Encrypt（本机 Caddy） | CF 边缘证书（本机无证书） |

香港机实测 80/443 当前是「安全组放行但无监听」（外部 check-host 返回
`Connection refused` 而非 timeout），所以两种方案都不用改安全组除 80/443 外的部分。

## 三、拓扑与配置

```
浏览器 ──3000──▶ new-api（香港容器）
                    │ 跨公网
                    ▼
          140.143.183.34:3306 (mysql8) / :6379 (redis6)   ← 腾讯云（仅数据库）
                    ▲
杭州主节点 121.41.113.239 (master，负责迁移/调度) 也连接这套数据库
```

| 项 | 默认值 |
|---|---|
| 容器名 | `new-api` |
| 镜像 | `new-api-custom:hk-latest` |
| 宿主机端口 | `3000`（`NEWAPI_PORT`） |
| 数据 | `/data/new-api/data:/data` |
| 日志 | `/data/new-api/logs:/app/logs` |
| 网络 | `newapi-net` |
| 角色 | `slave`（`NODE_TYPE`） |
| 节点名 | `new-api-hk-1`（`NODE_NAME`） |
| SQL_DSN | `root:622851Tt.@tcp(140.143.183.34:3306)/new-api` |
| Redis | `redis://root:622851Tt.@140.143.183.34:6379` |

## 四、可配置项

均支持环境变量覆盖：

| 变量 | 默认 | 说明 |
|---|---|---|
| `NEWAPI_IMAGE` | `new-api-custom:hk-latest` | 本地构建的镜像 tag |
| `NEWAPI_CONTAINER` | `new-api` | 容器名 |
| `NEWAPI_PORT` | `3000` | 直连模式宿主机端口 |
| `REPO_URL` / `REPO_BRANCH` | fork / `main` | 源码仓库与分支 |
| `SOURCE_DIR` | `/data/new-api/src` | 克隆目录 |
| `SOURCE_MODE` | `git` | `local`=用现有源码，不连 GitHub |
| `CHINA_HOST` | `140.143.183.34` | 腾讯云 DB/Redis 主机（杭州、香港两个节点共用） |
| `MYSQL_PORT` / `REDIS_PORT` | 3306 / 6379 | 端口 |
| `MYSQL_USER` / `MYSQL_PASSWORD` / `MYSQL_DB` | root / 622851Tt. / new-api | 凭据 |
| `REDIS_USER` / `REDIS_PASSWORD` | root / 622851Tt. | Redis ACL |
| `NODE_TYPE` | `slave` | 节点角色 |
| `NODE_NAME` | `new-api-hk-1` | 审计日志节点名 |
| `SESSION_SECRET` | 空 | 多节点建议两端同一随机串 |
| `BATCH_UPDATE_ENABLED` | `false` | 跨境场景即时写库更稳 |
| `TZ` | `Asia/Hong_Kong` | 时区 |
| `DOMAIN` | 空 | 非空则强制 Secure cookie + TRUSTED_URL |
| `INGRESS_PORT` | 空 | `DOMAIN` 非空时的监听端口 |
| `PRESERVE_OLD_ENV` | `true` | **重建时保留旧容器 env（LANGFUSE_* 等）** |
| `GOPROXY` | `https://goproxy.cn,direct` | 构建用 Go 代理 |
| `SWAP_SIZE_MB` | `4096` | install 脚本的 swap 大小，0=不配 |

## 五、常用运维

```sh
# 状态（容器 + 接口 + DB/Redis 可达性）
ssh root@47.76.143.111 'bash ~/deploy-newapi.sh status'

# 日志
ssh root@47.76.143.111 'bash ~/deploy-newapi.sh logs'

# 更新到 fork 最新代码（保留数据与旧 env）
ssh root@47.76.143.111 'bash ~/deploy-newapi.sh update'

# 改配置后重建（必须 update，restart 复用旧容器不改 env）
ssh root@47.76.143.111 'NODE_NAME=new-api-hk-2 bash ~/deploy-newapi.sh update'

# 进入容器
ssh root@47.76.143.111 'docker exec -it new-api sh'
```

## 六、跨境与安全注意

1. **明文跨公网**：MySQL/Redis 不带 TLS，密码与业务数据明文传输。国内安全组
   **只放行 `47.76.143.111`**，禁止对 `0.0.0.0/0` 开 3306/6379；示例密码 `622851Tt.`
   已在仓库中，务必改成强随机密码（国内与香港同步改）。
2. **计费严格性**：原子 DB 增量本身跨节点安全，但要求两端 `BATCH_UPDATE_ENABLED=false`，
   否则一端批量 flush 的滞后 DB 写会让另一端缓存回填偏高、可能超用。
3. **SESSION_SECRET**：两端设同一随机串，否则跨节点登录态不互认、各自重启后会话失效。
4. **审计日志**：`NODE_NAME=new-api-hk-1` 与杭州主节点（当前为 `new-api-hz-1`）、东京
   `new-api-overseas` 区分，便于定位来源。

## 七、故障排查

| 现象 | 处理 |
|---|---|
| `MySQL 端口不可达` | 国内安全组未放行 47.76.143.111，或 mysql8 容器停了 |
| `docker build` 被杀 / `Killed` | 内存不足；确认 `/swapfile` 已启用（`swapon --show`），或调大 `SWAP_SIZE_MB` 重跑 install |
| `docker-ce` 装不上 | 检查 `/etc/yum.repos.d/docker-ce.repo` 的 `baseurl` 是否指向 `.../centos/8/...` |
| 接口 502 / 连不上 | 安全组未放行 3000；`curl localhost:3000/api/status` 先在机内验证 |
| `SESSION_SECRET` 未设置告警 | 正常提示；多节点部署时设成与国内相同值 |
| 首次启动慢 | `AutoMigrate` 跨境执行，可能数十秒；看 `docker logs -f new-api` |
