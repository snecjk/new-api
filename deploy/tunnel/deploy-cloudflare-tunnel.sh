#!/usr/bin/env bash
#
# deploy-cloudflare-tunnel.sh
#
# 在没有 ICP 备案的云服务器（如阿里云杭州）上，用 Cloudflare Tunnel 把本地
# new-api 暴露到公网域名。流量走向：
#
#   客户端 ──443──▶ Cloudflare 边缘 ──隧道──▶ cloudflared（本机）
#                                                  │
#                                                  ▼
#                                            new-api:3000
#
# 为什么需要它：阿里云对「解析到本机 IP 但备案接入商不是阿里云」的域名会返回
# 403（Server: Beaver, "Non-compliance ICP Filing"），并在 TLS 层对未接入的
# SNI 直接 RST。Tunnel 是纯出站连接（cloudflared → Cloudflare:7844），
# 不监听入向端口，因此完全绕开备案拦截。
#
# 代价：请求多绕一跳 Cloudflare 边缘，实测每请求 +130~150ms；
#       且 Cloudflare 对单请求有 100 秒超时（超长 prompt 的冷启动会被掐断，
#       参考量级：按历史日志约 3% 的请求总时长超过 100 秒）。
#
# 用法（在服务器上，root）：
#   sudo TOKEN=<隧道token> bash deploy-cloudflare-tunnel.sh start
#   sudo bash deploy-cloudflare-tunnel.sh stop | restart | status | logs | uninstall
#
# 隧道 token 从 Cloudflare 控制台获取：
#   Zero Trust → Networks → Tunnels → 选中隧道 → Configure → Docker
# 形如 eyJhIjoi... 的长字符串。
#
# 前置：
#   1. 本机已运行 new-api 容器并加入 newapi-net（由 deploy-newapi.sh 创建）
#   2. 域名已托管在 Cloudflare，并在隧道里配好 Public Hostname
#      （公网主机名 → http://localhost:3000；不要指向 80/443，
#        否则会与 Caddy 的 HTTPS 跳转形成回环）

set -euo pipefail

# ---------------- 可配置项（均支持环境变量覆盖）----------------
TOKEN="${TOKEN:-}"                                   # 隧道 token（必填）
TOKEN_FILE="${TOKEN_FILE:-/etc/cloudflared/token}"   # token 落盘位置（600）
BIN="${BIN:-/usr/local/bin/cloudflared}"
SERVICE="${SERVICE:-cloudflared}"                    # systemd 单元名
CLOUDFLARED_VERSION="${CLOUDFLARED_VERSION:-latest}" # 下载版本，可钉死如 2026.12.0
DOWNLOAD_BASE="${DOWNLOAD_BASE:-https://github.com/cloudflare/cloudflared/releases}"
# 国内直连 GitHub Releases 常超时，可换成镜像前缀，如：
#   DOWNLOAD_BASE=https://ghfast.top/https://github.com/cloudflare/cloudflared/releases
SHARED_NETWORK="${SHARED_NETWORK:-newapi-net}"
UPSTREAM="${UPSTREAM:-new-api:3000}"                 # 健康检查用
# -------------------------------------------

log()  { echo -e "\033[34m[$(date '+%H:%M:%S')]\033[0m $*"; }
ok()   { echo -e "\033[32m[OK]\033[0m $*"; }
warn() { echo -e "\033[33m[WARN]\033[0m $*"; }
err()  { echo -e "\033[31m[ERROR]\033[0m $*" >&2; }

# 无参数或 -h/--help 时先打印用法（不要求 root）
if [[ $# -eq 0 || "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  cat <<EOF
用法：sudo [TOKEN=<隧道token>] bash $0 <command>

  start       安装 cloudflared + 写入 systemd 单元 + 连接隧道（需 TOKEN）
  stop        停止服务（保留单元与 token）
  restart     重启服务
  status      查看服务状态、边缘连接、本机 new-api 健康
  logs        跟随日志
  uninstall   停止并删除单元、token、二进制（不清理 Cloudflare 侧资源）

可配置环境变量：
  TOKEN              隧道 token（首次 start 必填）
  CLOUDFLARED_VERSION 默认 latest，可钉死版本
  DOWNLOAD_BASE      下载源前缀（国内可用镜像）
  UPSTREAM           健康检查目标，默认 new-api:3000
EOF
  exit 0
fi

if [[ $EUID -ne 0 ]]; then
  err "请以 root 身份运行：sudo bash $0 <command>"
  exit 1
fi

unit_exists()  { systemctl list-unit-files "${SERVICE}.service" >/dev/null 2>&1 \
                 && systemctl list-unit-files "${SERVICE}.service" | grep -q "^${SERVICE}.service"; }
service_active() { systemctl is-active --quiet "${SERVICE}"; }

# 架构映射：cloudflared 的 release 资产名不是 go 的 %m
detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    armv7l|armv6l) echo "arm" ;;
    *) err "不支持的架构：$(uname -m)"; exit 1 ;;
  esac
}

download_binary() {
  local arch url tmp
  arch="$(detect_arch)"
  if [[ "${CLOUDFLARED_VERSION}" == "latest" ]]; then
    url="${DOWNLOAD_BASE}/latest/download/cloudflared-linux-${arch}"
  else
    url="${DOWNLOAD_BASE}/download/${CLOUDFLARED_VERSION}/cloudflared-linux-${arch}"
  fi

  tmp="$(mktemp)"
  log "下载 cloudflared（linux-${arch}）..."
  if ! curl -fsSL --retry 2 -m 300 -o "${tmp}" "${url}"; then
    rm -f "${tmp}"
    err "下载失败：${url}"
    err "国内网络可换镜像后重试，例如："
    err "  DOWNLOAD_BASE=https://ghfast.top/https://github.com/cloudflare/cloudflared/releases bash \$0 start"
    exit 1
  fi
  install -m 755 "${tmp}" "${BIN}"
  rm -f "${tmp}"
  ok "已安装 $("${BIN}" --version)"
}

ensure_token() {
  if [[ -n "${TOKEN}" ]]; then
    umask 077
    mkdir -p "$(dirname "${TOKEN_FILE}")"
    printf '%s\n' "${TOKEN}" > "${TOKEN_FILE}"
    ok "token 已写入 ${TOKEN_FILE}（权限 600）"
    return 0
  fi
  if [[ -s "${TOKEN_FILE}" ]]; then
    log "复用已有 token：${TOKEN_FILE}"
    return 0
  fi
  err "缺少隧道 token。"
  err "  sudo TOKEN=<隧道token> bash \$0 start"
  err "token 获取：Cloudflare 控制台 → Zero Trust → Networks → Tunnels → Docker"
  exit 1
}

write_unit() {
  cat > "/etc/systemd/system/${SERVICE}.service" <<EOF
[Unit]
Description=Cloudflare Tunnel (new-api)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${BIN} --no-autoupdate tunnel run --token-file ${TOKEN_FILE}
Restart=always
RestartSec=5s
User=root
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable "${SERVICE}" >/dev/null 2>&1
  ok "systemd 单元已写入并设为开机自启"
}

# 等待隧道注册到至少一条 Cloudflare 边缘连接
wait_connected() {
  log "等待隧道连接 Cloudflare（最多 60 秒）..."
  local i=0
  while (( i < 30 )); do
    if journalctl -u "${SERVICE}" --since "-2min" --no-pager 2>/dev/null \
        | grep -q "Registered tunnel connection"; then
      ok "隧道已连接。"
      journalctl -u "${SERVICE}" --since "-2min" --no-pager 2>/dev/null \
        | grep -oE "location=[a-z0-9]+" | sort -u | tr '\n' ' ' \
        | sed 's/^/  边缘节点：/'
      return 0
    fi
    i=$((i+1)); sleep 2
  done
  warn "60 秒内未看到连接注册，查看日志：sudo bash $0 logs"
  return 1
}

cmd_start() {
  command -v curl >/dev/null 2>&1 || { err "缺少 curl"; exit 1; }
  systemctl is-active --quiet docker 2>/dev/null || true

  if [[ -x "${BIN}" ]]; then
    ok "cloudflared 已安装：$("${BIN}" --version)"
  else
    download_binary
  fi

  ensure_token
  write_unit

  if service_active; then
    log "服务已在运行，重启以应用最新 token/配置..."
    systemctl restart "${SERVICE}"
  else
    systemctl start "${SERVICE}"
  fi

  wait_connected || true

  log "本机健康检查（${UPSTREAM}）："
  if docker exec "$(docker ps -qf "name=${UPSTREAM%%:*}")" \
       wget -qO- "http://localhost:${UPSTREAM##*:}/api/status" 2>/dev/null \
       | grep -q '"success"[[:space:]]*:[[:space:]]*true'; then
    ok "本地 new-api 正常。"
  else
    warn "本地 new-api 探测失败，确认容器在运行：docker ps"
  fi

  cat <<'TIP'

下一步（在 Cloudflare 控制台完成，脚本无法代劳）：
  1. Networks → Tunnels → 选中本隧道 → Public Hostname → Add
     Subdomain=api  Domain=<你的域名>  Type=HTTP  URL=localhost:3000
     ⚠️ URL 填 localhost:3000，不要填 80/443（会与 Caddy 的 HTTPS 跳转回环）
  2. 保存后 Cloudflare 会自动把该主机名的 DNS 改成指向隧道的 CNAME（橙云）。
     如果此前已有一条灰云 A 记录指向本机 IP，必须先删除，否则不会生效。
  3. 验证：curl -s https://<你的域名>/api/status
TIP
}

cmd_stop() {
  if ! unit_exists; then
    warn "服务 ${SERVICE} 不存在。"
    return 0
  fi
  if service_active; then
    systemctl stop "${SERVICE}"
    ok "已停止（未删除单元与 token）。"
  else
    warn "服务已处于停止状态。"
  fi
}

cmd_restart() {
  if ! unit_exists; then
    err "服务未安装，先执行：sudo TOKEN=<token> bash $0 start"
    exit 1
  fi
  systemctl restart "${SERVICE}"
  wait_connected || true
}

cmd_status() {
  if ! unit_exists; then
    warn "服务 ${SERVICE} 不存在。"
    return 0
  fi
  systemctl status "${SERVICE}" --no-pager -l | head -20 || true

  # 连接注册只在进程启动时打印一次；服务跑久后近期日志里查不到，
  # 因此优先看最近一次注册记录，而非固定时间窗。
  log "边缘连接："
  local reg
  reg="$(journalctl -u "${SERVICE}" --no-pager 2>/dev/null \
         | grep "Registered tunnel connection" | tail -4)"
  if [[ -n "$reg" ]]; then
    echo "$reg" | sed -E 's/.*(location=[a-z0-9]+).*(protocol=[a-z0-9]+).*/  \1 \2/'
    local last_ts
    last_ts="$(echo "$reg" | tail -1 | awk '{print $1, $2, $3}')"
    log "  最近注册时间：${last_ts}（进程启动时注册，之后无变化属正常）"
  else
    warn "无连接注册记录，检查：sudo bash $0 logs"
  fi

  log "近期错误（若有）："
  local errs
  errs="$(journalctl -u "${SERVICE}" --since "-30min" --no-pager 2>/dev/null \
          | grep -E "ERR" | tail -3)"
  if [[ -n "$errs" ]]; then
    echo "$errs" | sed -E 's/^(.{0,160}).*/  \1/'
  else
    ok "  近 30 分钟无错误。"
  fi

  log "本机 new-api："
  if curl -fsS -m 10 "http://127.0.0.1:3000/api/status" 2>/dev/null \
       | grep -q '"success"[[:space:]]*:[[:space:]]*true'; then
    ok "http://127.0.0.1:3000 正常。"
  else
    warn "本机 3000 不可达（预期：容器只绑定 127.0.0.1，属正常时的检查点）。"
  fi
}

cmd_logs() {
  journalctl -u "${SERVICE}" -f --no-pager
}

cmd_uninstall() {
  if unit_exists; then
    systemctl stop "${SERVICE}" 2>/dev/null || true
    systemctl disable "${SERVICE}" >/dev/null 2>&1 || true
    rm -f "/etc/systemd/system/${SERVICE}.service"
    systemctl daemon-reload
    ok "已移除 systemd 单元。"
  fi
  [[ -f "${TOKEN_FILE}" ]] && rm -f "${TOKEN_FILE}" && ok "已删除 token 文件。"
  [[ -x "${BIN}" ]] && rm -f "${BIN}" && ok "已删除二进制。"
  cat <<'TIP'

注意：Cloudflare 侧的资源（隧道、Public Hostname、DNS 记录）未清理。
  需要时在控制台删除，或找回滚脚本 restore-dns.sh 还原 DNS。
TIP
}

case "${1:-}" in
  start)     cmd_start ;;
  stop)      cmd_stop ;;
  restart)   cmd_restart ;;
  status)    cmd_status ;;
  logs)      cmd_logs ;;
  uninstall) cmd_uninstall ;;
  *)
    err "未知命令：${1}"
    err "查看用法：bash $0 --help"
    exit 1 ;;
esac
