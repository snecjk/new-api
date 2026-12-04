# deploy/tunnel — 用 Cloudflare Tunnel 在未备案服务器上暴露 new-api

给「服务器在大陆云（如阿里云杭州），但域名没有备案或备案接入商不是该云」的场景用。

阿里云对这类域名有两种拦截，都实测过：

| 触发方式 | 表现 |
|---|---|
| HTTP（80）带未接入备案的 Host | `403 Forbidden`，`Server: Beaver`，页面文字 `Non-compliance ICP Filing`，跳 `aliyun.com/beian/beian-block` |
| HTTPS（443）带未接入备案的 SNI | TLS 握手直接被 `RST`（TCP 三次握手能完成，ClientHello 之后断） |

拦截**按域名精确匹配**，不是按 IP、也不是全站拦。实测对照：

```
example.com / github.com / taobao.com  → 200 通过
litemall.asia / *.litemall.asia        → 403 或 RST
```

> ⚠️ 拦截是**延迟生效**的。域名刚切到该云 IP 时可能短暂可用，几分钟到几十分钟后备案系统查到就加入拦截。
> 所以「刚测试通过」不能作为可用性结论——必须等一段时间后复测。

Tunnel 能绕开它，因为 `cloudflared` 是**纯出站**连接（→ Cloudflare:7844），不监听任何入向端口；
客户端访问的是 Cloudflare 边缘 IP，SNI 是 `argotunnel.com`，不会命中备案拦截。

## 拓扑

```
客户端 ──443──▶ Cloudflare 边缘 ──隧道(出站)──▶ cloudflared（阿里云本机）
                                                    │
                                                    ▼
                                              new-api:3000 ──▶ 远端 MySQL / Redis
```

注意 `new-api` 上跑的是 **slave 节点**（`NODE_TYPE=slave`）：不执行数据库迁移、不跑定时任务，
这些仍由 master 节点负责。多个节点共享同一套 MySQL/Redis。

## 代价（务必先看清）

1. **每请求多绕一跳 Cloudflare 边缘**，实测 **+130~150 ms**，TTFB 约 1.0~1.3 s。
2. **Cloudflare 单请求 100 秒超时**。按历史日志统计，约 **3%** 的请求总时长超过 100 秒
   （主要是超长 prompt 的冷缓存），这部分会被掐断。

作为交换：出口带宽从 3 Mbps 提升到 80+ Mbps，上传 1.8 MB 请求体从 12~26 秒降到 **0.18 秒**。
所以「绕路 130 ms」相对收益可以忽略，但 100 秒上限需要业务侧知情。

## 部署顺序

| 步骤 | 动作 |
|------|------|
| 1 | 在目标机上部署 new-api（slave 模式），加入 `newapi-net` |
| 2 | Cloudflare 控制台创建 Tunnel，拿到 token |
| 3 | 本机执行 `deploy-cloudflare-tunnel.sh start`（token 通过环境变量传入） |
| 4 | 控制台配 Public Hostname，并确认 DNS 变成指向隧道的 CNAME |

### 1. new-api 容器（关键环境变量）

```bash
docker run -d --name new-api --restart always --network newapi-net \
  -p 127.0.0.1:3000:3000 \
  -v /data/new-api/data:/data -v /data/new-api/logs:/app/logs \
  -e NODE_TYPE=slave \
  -e NODE_NAME=new-api-hz-1 \
  -e "SQL_DSN=root:<pass>@tcp(<master>:3306)/new-api?charset=utf8mb4&parseTime=True&loc=Local&timeout=10s" \
  -e "REDIS_CONN_STRING=redis://root:<pass>@<master>:6379" \
  -e BATCH_UPDATE_ENABLED=true \
  -e ERROR_LOG_ENABLED=true \
  -e TZ=Asia/Shanghai \
  -e "SESSION_SECRET=<与 master 相同的固定值>" \
  -e "CRYPTO_SECRET=<同上>" \
  -e SESSION_COOKIE_SECURE=true \
  -e "SESSION_COOKIE_TRUSTED_URL=https://<你的域名>" \
  -e "TRUSTED_PROXIES=127.0.0.0/8,10.0.0.0/8,172.16.0.0/12" \
  <image> --log-dir /app/logs
```

三点必须注意：

- **`SESSION_SECRET` / `CRYPTO_SECRET` 必须与 master 一致。** 两者默认在进程启动时随机生成
  （`common/constants.go`），不设的话每次重启都换值：
  - `SessionSecret` 用于签发/校验 access/refresh token（`service/auth_token.go`）——各节点不一致会导致
    在 A 节点登录的用户被 B 节点判为无效。
  - `CryptoSecret` 用于对 Redis 里的 token 缓存 key 做 HMAC（`model/token_cache.go`）——不一致会让
    各节点算出不同的 key，缓存分裂、`remain_quota` 各扣各的。
- **`TRUSTED_PROXIES` 要包含 `127.0.0.0/8`。** 隧道回源是 `localhost`，不加的话日志里客户端 IP 全是
  `10.255.1.1` 之类的内部地址（实测确认过）。
- **只绑 `127.0.0.1:3000`。** 不需要对公网开端口，入向由隧道负责。

### 2. Cloudflare 创建 Tunnel

```
Zero Trust → Networks → Tunnels → Create a tunnel → Cloudflared
→ 名字例如 newapi-hz → 保存
→ 该页面选择 Docker，复制 cloudflared service install eyJ... 里的 token
```

### 3. 本机启动隧道

```bash
sudo TOKEN='eyJhIjoi...' bash deploy-cloudflare-tunnel.sh start
```

脚本会：下载 cloudflared（GitHub 直连超时可用 `DOWNLOAD_BASE` 镜像）→ 写 `/etc/cloudflared/token`（600）
→ 写 systemd 单元并设为开机自启 → 启动 → 等待 `Registered tunnel connection`。

### 4. 配 Public Hostname

```
Networks → Tunnels → 选中隧道 → Public Hostname → Add a public hostname
  Subdomain : api
  Domain    : <你的域名>
  Type      : HTTP
  URL       : localhost:3000
```

**URL 必须填 `localhost:3000`**，不要填 80/443：Caddy 会把 80 跳转到 443，隧道再跳转会形成回环。

**保存后 Cloudflare 会自动建一条指向 `<隧道ID>.cfargotunnel.com` 的 CNAME（橙云）。**

若该主机名此前已有一条**灰云 A 记录指向本机 IP**，Cloudflare 不会覆盖它，必须手动删除，
否则解析仍走旧 IP、流量不经隧道（表现为访问超时或 403）。

## 常用命令

```bash
sudo bash deploy-cloudflare-tunnel.sh start      # 安装并启动（首次需 TOKEN）
sudo bash deploy-cloudflare-tunnel.sh status     # 服务状态 + 边缘连接 + 本机健康
sudo bash deploy-cloudflare-tunnel.sh logs       # 跟随日志
sudo bash deploy-cloudflare-tunnel.sh restart
sudo bash deploy-cloudflare-tunnel.sh stop
sudo bash deploy-cloudflare-tunnel.sh uninstall  # 移除本机单元/二进制/token（不动 CF 侧资源）
```

国内网络下载 cloudflared 失败时：

```bash
sudo DOWNLOAD_BASE=https://ghfast.top/https://github.com/cloudflare/cloudflared/releases \
     TOKEN='eyJ...' bash deploy-cloudflare-tunnel.sh start
```

## 回滚 DNS

本目录已附一份**切隧道之前**的快照 [`litemall-dns.pre-tunnel.json`](litemall-dns.pre-tunnel.json)，
其中 `litemall.asia` / `www.litemall.asia` 仍是 `A 140.143.183.34, proxied=false`。

```bash
export CF_API_TOKEN=<token>   # 需要 Zone.DNS Edit 权限

# 只还原本次改动过的两条（推荐：不碰 langfuse/muse/mail 等未变动记录）
./restore-dns.sh from-backup --zone 2162dda6c8e808ac705e7f705fa15922 \
  --records litemall-dns.pre-tunnel.json \
  --only litemall.asia,www.litemall.asia

# 或还原快照里全部 A/AAAA/CNAME
./restore-dns.sh from-backup --zone 2162dda6c8e808ac705e7f705fa15922 \
                             --records litemall-dns.pre-tunnel.json

# 或只还原单条
./restore-dns.sh set --zone 2162dda6c8e808ac705e7f705fa15922 \
   --name litemall.asia --type A --content 140.143.183.34 \
   --record-id 845c34aa257be96a4a459ebdab4deff7 --proxied false
```

> ⚠️ **备份一定要在切换之前做。** 切换之后再 `backup`，抓到的已经是隧道 CNAME，
> 回滚时会把隧道配置又写回去。`from-backup` 不区分记录来源，只按文件内容还原。

自备备份的做法：

```bash
./restore-dns.sh backup --zone <zoneId> --out litemall-dns.json   # 切之前执行
```

## 排障

| 现象 | 原因 / 处理 |
|------|-------------|
| `curl` 返回 403，页面含 `Non-compliance ICP Filing` | DNS 还指向本机 IP（灰云 A 记录没删），流量没走隧道。删除该记录，确认变成 `*.cfargotunnel.com` 的橙云 CNAME |
| TLS 握手直接 RST，`curl` 返回 000 | 同上——请求打到了本机 443 并被备案拦截 |
| `curl` 走的是旧的 IP | 本机/运营商 DNS 缓存。`dig @1.1.1.1 <域名>` 对比权威结果；必要时 `sudo killall -HUP mDNSResponder` |
| 访问 502 / 530 | 隧道未连上，或 Public Hostname 的 URL 填错。`systemctl status cloudflared`，日志里找 `Registered tunnel connection` |
| 日志里客户端 IP 全是 `10.255.x.x` | 容器没设 `TRUSTED_PROXIES` |
| 超长请求被掐断（约 100 秒） | Cloudflare 单请求上限。切流后实测 **2.6%** 的请求总时长超过 100s（p99≈125s）。这类请求需要直连线路（备案）或减少 prompt 体积 |
| 隧道连到远端节点（如 `sjc`）而非亚太 | Cloudflare 按就近/负载分配。可在 `cloudflared` 启动参数加 `--region`，或改协议（`--protocol http2`）实测对比 |

### `context canceled` 不是隧道故障

`cloudflared` 日志里常见的这两条，绝大多数是**客户端主动断开**，不是隧道问题：

```
ERR Request failed error="Incoming request ended abruptly: context canceled"
ERR Request failed error="stream N canceled by remote with error code 0"
```

判断方法：到 new-api 日志里看同一时刻的记录。若是
`stream ended: reason=client_gone end_error="context canceled"`，说明客户端在流式输出中途关掉了连接
（用户关页面、SDK 超时重试等），new-api 会按已用量正常结算并写入 consume log。
实测比例：正常完成 145 次 vs 客户端断开 2 次。

## 长期建议

Tunnel 是**绕开备案的技术手段，不等于合规**。彻底解法仍是办理
「**新增接入**」备案（把域名的接入商从原云改为当前云，不是重新备案），
通常 1–20 个工作日。备案接通后可直连本机，去掉 130 ms 绕路和 100 秒上限:

```bash
# 备案接通后：还原 DNS 直连 + 停掉隧道
./restore-dns.sh from-backup --zone <zoneId> --records litemall-dns.json
sudo bash deploy-cloudflare-tunnel.sh stop
```

## 相关脚本

| 脚本 | 作用 |
|------|------|
| [`deploy-cloudflare-tunnel.sh`](deploy-cloudflare-tunnel.sh) | 安装 cloudflared、写 systemd 单元、连接隧道 |
| [`restore-dns.sh`](restore-dns.sh) | 备份 / 回滚 Cloudflare DNS 记录 |
| [`litemall-dns.pre-tunnel.json`](litemall-dns.pre-tunnel.json) | 切隧道前的 DNS 快照，用于一键回滚 |

同仓库另有两套部署方式，按场景选用：

- [`deploy/china/`](../china/) — 大陆已备案服务器，Caddy 直接 HTTPS 反代
- [`deploy/overseas/`](../overseas/) — 东京节点（Ubuntu）+ 国内 MySQL/Redis
- [`deploy/hongkong/`](../hongkong/) — 香港节点（Alibaba Cloud Linux 3）+ 国内 MySQL/Redis
