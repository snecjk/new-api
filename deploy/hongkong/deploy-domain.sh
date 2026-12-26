#!/usr/bin/env bash
#
# deploy-domain.sh  (香港节点 / hongkong)
#
# 给香港节点的 new-api 挂域名 HTTPS。两种模式，按 DNS 记录类型选：
#
#   MODE=direct  （默认）DNS 为【灰云】A 记录，直连本机 IP
#       客户端 ──443──▶ 本机 Caddy（Let's Encrypt 自动证书）──▶ new-api:3000
#       要求：DNS 解析到本机公网 IP，且 80/443 对公网可达（签证书要用 80/443）。
#       香港/海外服务器不需要 ICP 备案，可直接对大陆签发并访问。
#
#   MODE=tunnel  Cloudflare Tunnel（纯出站，不监听入向端口）
#       客户端 ──443──▶ Cloudflare 边缘 ──隧道──▶ cloudflared ──▶ new-api:3000
#       要求：80/443 不通、或不想暴露本机 IP 时用。DNS 用 CF 控制台自动建的
#       CNAME（橙云）指向 <tunnel-id>.cfargotunnel.com。
#       此模式不启用本机 Caddy；new-api 需要切到 DOMAIN= 模式（Secure cookie）。
#
# 与 deploy/china/deploy-domain.sh 的差异：中国节点只支持 direct（须备案+自有域名），
# 香港节点额外支持 tunnel，且域名只有单个（不带裸域）。
#
# 用法（在香港服务器上，root）：
#   sudo DOMAIN=hk.litemall.asia bash deploy-domain.sh start                  # 灰云 A 记录 + Caddy
#   sudo DOMAIN=hk.litemall.asia MODE=tunnel TOKEN=eyJ... bash deploy-domain.sh start   # Cloudflare Tunnel
#   sudo bash deploy-domain.sh stop | restart | status | logs | update
#
# 常用可配置项（环境变量）：
#   DOMAIN            主域名（必填），如 hk.litemall.asia
#   MODE              direct（默认）| tunnel
#   TOKEN             mode=tunnel 时的隧道 token
#   ACME_EMAIL        Let's Encrypt 通知邮箱（建议填）
#   CADDY_CONTAINER   caddy（默认）
#   UPSTREAM          new-api:3000（默认）
#   TUNNEL_SERVICE    cloudflared（默认 systemd 单元名）

set -euo pipefail

DOMAIN="${DOMAIN:-hk.litemall.asia}"
MODE="${MODE:-direct}"
TOKEN="${TOKEN:-}"
ACME_EMAIL="${ACME_EMAIL:-}"
CADDY_IMAGE="${CADDY_IMAGE:-caddy:2}"
CADDY_CONTAINER="${CADDY_CONTAINER:-caddy}"
CADDY_BASE_DIR="${CADDY_BASE_DIR:-/data/caddy}"
SHARED_NETWORK="${SHARED_NETWORK:-newapi-net}"
UPSTREAM="${UPSTREAM:-new-api:3000}"
TUNNEL_SERVICE="${TUNNEL_SERVICE:-cloudflared}"
CLOUDFLARED_BIN="${CLOUDFLARED_BIN:-/usr/local/bin/cloudflared}"
TUNNEL_TOKEN_FILE="${TUNNEL_TOKEN_FILE:-/etc/cloudflared/token}"
CLOUDFLARED_VERSION="${CLOUDFLARED_VERSION:-latest}"
DOWNLOAD_BASE="${DOWNLOAD_BASE:-https://github.com/cloudflare/cloudflared/releases}"

log()  { echo -e "\033[34m[$(date '+%H:%M:%S')]\033[0m $*"; }
ok()   { echo -e "\033[32m[OK]\033[0m $*"; }
warn() { echo -e "\033[33m[WARN]\033[0m $*"; }
err()  { echo -e "\033[31m[ERROR]\033[0m $*" >&2; }

if [[ $EUID -ne 0 ]]; then
  err "请以 root 身份运行：sudo bash $0 <command>"
  exit 1
fi
command -v docker >/dev/null 2>&1 || { err "未检测到 docker，请先运行 install-docker.sh。"; exit 1; }

ensure_upstream() {
  docker network ls --format '{{.Name}}' | grep -qx "${SHARED_NETWORK}" || {
    err "docker 网络 ${SHARED_NETWORK} 不存在，请先运行 deploy-newapi.sh start。"
    exit 1
  }
  docker ps --format '{{.Names}}' | grep -qx "${UPSTREAM%%:*}" || {
    err "上游容器 ${UPSTREAM%%:*} 未在运行，请先运行 deploy-newapi.sh start。"
    exit 1
  }
}

# ---------------- direct 模式：Caddy ----------------
write_caddyfile() {
  mkdir -p "${CADDY_BASE_DIR}/data" "${CADDY_BASE_DIR}/config"
  local file="${CADDY_BASE_DIR}/Caddyfile" site=""
  if [[ -f "$file" ]] && grep -qx '# BEGIN workbuddy-hk' "$file"; then
    grep -qx '# END workbuddy-hk' "$file" || return 1
    site=$(sed -n '/^# BEGIN workbuddy-hk$/,/^# END workbuddy-hk$/p' "$file")
  fi
  {
    if [[ -n "${ACME_EMAIL}" ]]; then
      printf '{\n\temail %s\n}\n\n' "${ACME_EMAIL}"
    fi
    printf '%s {\n\tencode gzip zstd\n\treverse_proxy %s\n}\n' "${DOMAIN}" "${UPSTREAM}"
    if [[ -n "$site" ]]; then printf '%s\n' "$site"; fi
  } > "${CADDY_BASE_DIR}/Caddyfile"
  ok "Caddyfile 已写入 ${CADDY_BASE_DIR}/Caddyfile"
}

caddy_exists()  { docker ps -a --format '{{.Names}}' | grep -qx "${CADDY_CONTAINER}"; }
caddy_running() { docker ps    --format '{{.Names}}' | grep -qx "${CADDY_CONTAINER}"; }

create_caddy() {
  log "拉取 Caddy 镜像 ${CADDY_IMAGE}..."
  docker pull "${CADDY_IMAGE}" >/dev/null
  log "启动 Caddy（80/443 -> ${UPSTREAM}）..."
  docker run -d \
    --name "${CADDY_CONTAINER}" \
    --restart always \
    --network "${SHARED_NETWORK}" \
    -p 80:80 -p 443:443 -p 443:443/udp \
    -v "${CADDY_BASE_DIR}/data:/data" \
    -v "${CADDY_BASE_DIR}/config:/config" \
    -v "${CADDY_BASE_DIR}/Caddyfile:/etc/caddy/Caddyfile:ro" \
    "${CADDY_IMAGE}" >/dev/null
}

wait_cert() {
  log "等待 Let's Encrypt 证书签发（最多 180 秒）..."
  local i=0
  while (( i < 90 )); do
    if docker logs "${CADDY_CONTAINER}" 2>&1 | grep -qE "certificate obtained successfully"; then
      ok "证书已签发。"
      return 0
    fi
    i=$((i+1)); sleep 2
  done
  warn "180 秒内未确认证书签发，用 sudo bash $0 logs 查看（常见：80/443 未放行、DNS 未生效）。"
  return 1
}

start_direct() {
  ensure_upstream
  write_caddyfile
  if caddy_running; then
    ok "Caddy 已在运行，重载配置..."
    docker exec "${CADDY_CONTAINER}" caddy reload --config /etc/caddy/Caddyfile 2>/dev/null \
      || docker restart "${CADDY_CONTAINER}" >/dev/null
  elif caddy_exists; then
    docker rm -f "${CADDY_CONTAINER}" >/dev/null
    create_caddy
  else
    create_caddy
  fi
  wait_cert || true
  log "外部验证 https://${DOMAIN}/api/status ..."
  if curl -fsS -m 15 "https://${DOMAIN}/api/status" | grep -q '"success"[[:space:]]*:[[:space:]]*true'; then
    ok "https://${DOMAIN} 已可访问。"
  else
    warn "暂未通过验证：证书可能仍在签发；确认 DNS 已指向 47.76.143.111 且 80/443 放行。"
  fi
}

# ---------------- tunnel 模式：cloudflared ----------------
detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) err "不支持的架构：$(uname -m)"; exit 1 ;;
  esac
}

install_cloudflared() {
  if command -v cloudflared >/dev/null 2>&1; then
    ok "已安装 cloudflared：$(cloudflared --version 2>&1 | head -1)"
    return 0
  fi
  local url tmp
  url="${DOWNLOAD_BASE}/latest/download/cloudflared-linux-$(detect_arch)"
  [[ "${CLOUDFLARED_VERSION}" != "latest" ]] && \
    url="${DOWNLOAD_BASE}/download/${CLOUDFLARED_VERSION}/cloudflared-linux-$(detect_arch)"
  tmp="$(mktemp)"
  log "下载 cloudflared：${url}"
  if ! curl -fsSL --retry 2 -m 300 -o "${tmp}" "${url}"; then
    rm -f "${tmp}"
    err "下载失败。可换镜像重试：DOWNLOAD_BASE=https://ghfast.top/https://github.com/cloudflare/cloudflared/releases bash \$0 start"
    exit 1
  fi
  install -m 755 "${tmp}" "${CLOUDFLARED_BIN}"
  rm -f "${tmp}"
  ok "已安装 $(${CLOUDFLARED_BIN} --version)"
}

write_tunnel_service() {
  mkdir -p "$(dirname "${TUNNEL_TOKEN_FILE}")"
  chmod 700 "$(dirname "${TUNNEL_TOKEN_FILE}")"
  printf '%s' "${TOKEN}" > "${TUNNEL_TOKEN_FILE}"
  chmod 600 "${TUNNEL_TOKEN_FILE}"

  cat > "/etc/systemd/system/${TUNNEL_SERVICE}.service" <<UNIT
[Unit]
Description=cloudflared tunnel (new-api ${DOMAIN})
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
ExecStart=${CLOUDFLARED_BIN} --no-autoupdate tunnel run --token-file ${TUNNEL_TOKEN_FILE}
Restart=always
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT
  systemctl daemon-reload
  systemctl enable --now "${TUNNEL_SERVICE}"
  ok "systemd 单元 ${TUNNEL_SERVICE} 已启用。"
}

start_tunnel() {
  [[ -n "${TOKEN}" ]] || { err "MODE=tunnel 需要 TOKEN=<Cloudflare 隧道 token>"; exit 1; }
  ensure_upstream

  # tunnel 模式下入向无 80/443，new-api 需在 DOMAIN 模式（Secure cookie）
  # 由 deploy-newapi.sh 的 DOMAIN= 分支负责，这里只提示。
  warn "tunnel 模式要求 new-api 以 DOMAIN=${DOMAIN} 重建（Secure cookie）："
  warn "  DOMAIN=${DOMAIN} bash ~/deploy-newapi.sh update"

  install_cloudflared
  write_tunnel_service

  log "等待隧道连接注册（最多 90 秒）..."
  local i=0
  while (( i < 45 )); do
    if journalctl -u "${TUNNEL_SERVICE}" --no-pager -n 60 2>/dev/null | grep -q "Registered tunnel connection"; then
      ok "隧道已注册。"
      break
    fi
    i=$((i+1)); sleep 2
  done
  (( i >= 45 )) && warn "未见 'Registered tunnel connection'，用 sudo bash $0 logs 查看。"

  log "外部验证 https://${DOMAIN}/api/status ..."
  if curl -fsS -m 20 "https://${DOMAIN}/api/status" | grep -q '"success"[[:space:]]*:[[:space:]]*true'; then
    ok "https://${DOMAIN} 已可访问（经 Cloudflare Tunnel）。"
  else
    warn "暂未通过：确认 CF 控制台已为该隧道添加 Public Hostname ${DOMAIN} -> http://localhost:3000，"
    warn "且 DNS 记录是橙云 CNAME（不是灰云 A 记录）。"
  fi
}

# ---------------- 子命令 ----------------
cmd_start() {
  case "${MODE}" in
    direct) start_direct ;;
    tunnel) start_tunnel ;;
    *) err "MODE 只能是 direct 或 tunnel：${MODE}"; exit 1 ;;
  esac
}

cmd_stop() {
  case "${MODE}" in
    direct)
      caddy_exists && { docker stop "${CADDY_CONTAINER}" >/dev/null; ok "Caddy 已停止。"; } \
                    || warn "Caddy 容器不存在。"
      ;;
    tunnel)
      systemctl stop "${TUNNEL_SERVICE}" 2>/dev/null && ok "cloudflared 已停止。" || warn "服务不存在。"
      ;;
  esac
}

cmd_restart() { cmd_stop; cmd_start; }

cmd_status() {
  case "${MODE}" in
    direct)
      caddy_exists || { warn "Caddy 容器不存在。"; return 0; }
      docker ps -a --filter "name=^${CADDY_CONTAINER}$" \
        --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
      curl -fsS -m 10 "https://${DOMAIN}/api/status" | grep -q '"success"[[:space:]]*:[[:space:]]*true' \
        && ok "https://${DOMAIN} 正常。" || warn "https://${DOMAIN} 不可达。"
      ;;
    tunnel)
      systemctl --no-pager -l status "${TUNNEL_SERVICE}" 2>/dev/null | head -12 || warn "服务不存在。"
      journalctl -u "${TUNNEL_SERVICE}" --no-pager -n 5 2>/dev/null | tail -5
      ;;
  esac
}

cmd_logs() {
  case "${MODE}" in
    direct) caddy_exists || { err "Caddy 容器不存在。"; exit 1; }; docker logs -f --tail 200 "${CADDY_CONTAINER}" ;;
    tunnel) journalctl -u "${TUNNEL_SERVICE}" -f -n 100 ;;
  esac
}

cmd_update() {
  case "${MODE}" in
    direct)
      ensure_upstream; write_caddyfile
      caddy_exists && docker rm -f "${CADDY_CONTAINER}" >/dev/null
      create_caddy; wait_cert || true
      ok "Caddy 已更新。"
      ;;
    tunnel)
      [[ -n "${TOKEN}" ]] || { err "MODE=tunnel 更新需要 TOKEN"; exit 1; }
      install_cloudflared; write_tunnel_service
      ok "cloudflared 已更新。"
      ;;
  esac
}

usage() {
  cat <<EOF
用法: sudo DOMAIN=<域名> [MODE=direct|tunnel] bash $0 <command>

命令: start | stop | restart | status | logs | update

模式:
  direct  （默认）灰云 A 记录直连本机 IP，Caddy 自动签发 Let's Encrypt 证书
  tunnel  Cloudflare Tunnel 纯出站（80/443 不通时用），需 TOKEN

环境变量:
  DOMAIN         主域名（默认 hk.litemall.asia）
  MODE           direct | tunnel（默认 direct）
  TOKEN          MODE=tunnel 必填（CF 控制台 Zero Trust → Tunnels → 复制 token）
  ACME_EMAIL     Let's Encrypt 通知邮箱（建议）
  UPSTREAM       回源地址（默认 new-api:3000）
EOF
}

case "${1:-}" in
  start)        cmd_start ;;
  stop)         cmd_stop ;;
  restart)      cmd_restart ;;
  status)       cmd_status ;;
  logs)         cmd_logs ;;
  update)       cmd_update ;;
  ""|-h|--help) usage ;;
  *) err "未知命令: $1"; usage; exit 1 ;;
esac
