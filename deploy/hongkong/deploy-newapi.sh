#!/usr/bin/env bash
#
# deploy-newapi.sh  (香港节点 / hongkong)
#
# 在香港服务器上把 new-api 以 docker 容器方式部署起来，复用腾讯云服务器
# (140.143.183.34，仅运行 MySQL 与 Redis) 上已部署好的 MySQL 8 与 Redis 6 —— 多节点共享同一套数据库与缓存。
# 香港节点以 slave 角色运行（NODE_TYPE=slave），不跑后台迁移/调度/清理任务
# （这些由杭州主节点 121.41.113.239 负责），仅对外提供 relay 服务并如实计费。
#
# 镜像来源：从 fork（REPO_URL）克隆源码，在本地 docker build（多阶段 Dockerfile：
#           bun 前端 + Go 后端，均在容器内完成）。每次 update 自动拉最新代码并重建。
#
# 与 deploy/overseas/deploy-newapi.sh 的差异：
#   - 默认不绑定域名（DOMAIN 空），直接发布宿主机 NEWAPI_PORT=3000，需在云安全组放行；
#     有域名/反代时用 DOMAIN=<域名> 切换成 HTTPS cookie 模式。
#   - 重建容器时【默认保留旧容器环境变量】：先把旧容器 env 导出为 --env-file，
#     再用显式 -e 覆盖关键项。这样 LANGFUSE_* 等额外配置不会因重建丢失。
#   - 构建前检查 swap/内存：2G 内存构建镜像容易 OOM，缺 swap 时告警提示。
#
# 用法（在香港服务器上）：
#   sudo bash deploy-newapi.sh start    # 首次部署/启动（克隆 + 构建 + 启动）
#   sudo bash deploy-newapi.sh stop     # 停止（不删容器，数据保留）
#   sudo bash deploy-newapi.sh restart  # 重启（stop + start；复用旧容器，不改 env）
#   sudo bash deploy-newapi.sh status   # 容器状态 + 接口健康 + 连接目标
#   sudo bash deploy-newapi.sh logs     # 跟随日志（Ctrl-C 退出）
#   sudo bash deploy-newapi.sh update   # 拉取最新代码 + 重建镜像 + 重建容器
#
# 目标服务器（香港）：47.76.143.111   SSH 端口 22
#
# 需要以 root 身份运行。

set -euo pipefail

# ---------------- 可配置项（均支持环境变量覆盖）----------------
NEWAPI_IMAGE="${NEWAPI_IMAGE:-new-api-custom:hk-latest}"
NEWAPI_CONTAINER="${NEWAPI_CONTAINER:-new-api}"
NEWAPI_PORT="${NEWAPI_PORT:-3000}"          # 直连模式（DOMAIN 空时）宿主机端口

# ---- 源码与镜像构建 ----
REPO_URL="${REPO_URL:-https://github.com/snecjk/new-api.git}"
REPO_BRANCH="${REPO_BRANCH:-main}"
SOURCE_DIR="${SOURCE_DIR:-/data/new-api/src}"
# git= start/update 自动克隆/拉取 fork（默认）；local= 直接用 SOURCE_DIR 现有源码
SOURCE_MODE="${SOURCE_MODE:-git}"
GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"

# 持久化目录
NEWAPI_DATA_DIR="${NEWAPI_DATA_DIR:-/data/new-api/data}"
NEWAPI_LOG_DIR="${NEWAPI_LOG_DIR:-/data/new-api/logs}"
SHARED_NETWORK="${SHARED_NETWORK:-newapi-net}"

# ---- 腾讯云服务器（共享的 MySQL + Redis）----
CHINA_HOST="${CHINA_HOST:-140.143.183.34}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
REDIS_PORT="${REDIS_PORT:-6379}"
MYSQL_USER="${MYSQL_USER:-root}"
MYSQL_PASSWORD="${MYSQL_PASSWORD:-622851Tt.}"
MYSQL_DB="${MYSQL_DB:-new-api}"
REDIS_USER="${REDIS_USER:-root}"
REDIS_PASSWORD="${REDIS_PASSWORD:-622851Tt.}"

# ---- 多节点配置 ----
NODE_TYPE="${NODE_TYPE:-slave}"
NODE_NAME="${NODE_NAME:-new-api-hk-1}"
SESSION_SECRET="${SESSION_SECRET:-}"
BATCH_UPDATE_ENABLED="${BATCH_UPDATE_ENABLED:-false}"

# ---- 业务参数 ----
TZ="${TZ:-Asia/Hong_Kong}"
ERROR_LOG_ENABLED="${ERROR_LOG_ENABLED:-true}"

# ---- 入口 ----
# DOMAIN 空 = 直接发布宿主机 NEWAPI_PORT（HTTP，需云安全组放行，不设 Secure cookie）。
# DOMAIN 非空 = 反代 HTTPS 模式，强制注入 SESSION_COOKIE_SECURE=true + TRUSTED_URL。
DOMAIN="${DOMAIN:-}"
INGRESS_PORT="${INGRESS_PORT:-}"     # DOMAIN 非空时：非空=直接监听该端口(云端反代回源)；空=仅 127.0.0.1:3000
TRUSTED_PROXIES="${TRUSTED_PROXIES:-}"
DEBUG_BIND="${DEBUG_BIND:-}"

# 重建容器时保留旧容器环境变量（LANGFUSE_* 等）。false=只用本脚本的 env。
PRESERVE_OLD_ENV="${PRESERVE_OLD_ENV:-true}"

HEALTH_WAIT_ROUNDS="${HEALTH_WAIT_ROUNDS:-60}"
HEALTH_WAIT_INTERVAL="${HEALTH_WAIT_INTERVAL:-2}"
# ----------------------------------------

log()  { echo -e "\033[34m[$(date '+%H:%M:%S')]\033[0m $*"; }
ok()   { echo -e "\033[32m[OK]\033[0m $*"; }
warn() { echo -e "\033[33m[WARN]\033[0m $*"; }
err()  { echo -e "\033[31m[ERROR]\033[0m $*" >&2; }

usage() {
  cat <<EOF
用法: sudo bash $0 <command>

命令:
  start     首次部署或启动（克隆源码 + 构建镜像 + 启动容器）
  stop      停止容器（不删除，数据保留）
  restart   重启容器（复用旧容器，不改 env）
  status    容器状态、接口健康、跨境连接目标
  logs      跟随日志（Ctrl-C 退出）
  update    拉取最新代码 + 重建镜像 + 重建容器（改配置/升级后用它）

常用覆盖:
  DOMAIN=api.example.com      切 HTTPS 反代模式（强制 Secure cookie）
  NODE_NAME=new-api-hk-1      审计日志节点名
  PRESERVE_OLD_ENV=true       重建时保留旧容器环境变量（默认 true）
  SOURCE_MODE=local           用 SOURCE_DIR 现有源码，不连 GitHub
EOF
}


if [[ "${1:-}" == "-h" || "${1:-}" == "--help" ]]; then
  usage
  exit 0
fi

if [[ $EUID -ne 0 ]]; then
  err "请以 root 身份运行：sudo bash $0 <command>"
  exit 1
fi

if ! command -v docker >/dev/null 2>&1; then
  err "未检测到 docker，请先运行 install-docker.sh。"
  exit 1
fi

if [[ "${SOURCE_MODE}" == "git" ]] && ! command -v git >/dev/null 2>&1; then
  err "未检测到 git（SOURCE_MODE=git 需要）：sudo bash install-docker.sh"
  exit 1
fi

sql_dsn="${MYSQL_USER}:${MYSQL_PASSWORD}@tcp(${CHINA_HOST}:${MYSQL_PORT})/${MYSQL_DB}"
redis_conn="redis://${REDIS_USER}:${REDIS_PASSWORD}@${CHINA_HOST}:${REDIS_PORT}"

# ---------------- 前置检查 ----------------
tcp_reachable() {
  local host="$1" port="$2"
  if command -v nc >/dev/null 2>&1; then
    nc -z -w 8 "$host" "$port" >/dev/null 2>&1
  else
    timeout 8 bash -c "printf '' >/dev/tcp/$host/$port" >/dev/null 2>&1
  fi
}

preflight() {
  log "前置自检：腾讯云 ${CHINA_HOST} 的 MySQL:${MYSQL_PORT} / Redis:${REDIS_PORT} ..."
  local fail=0
  tcp_reachable "${CHINA_HOST}" "${MYSQL_PORT}" \
    && ok "MySQL 端口可达：${CHINA_HOST}:${MYSQL_PORT}" \
    || { err "MySQL 端口不可达：${CHINA_HOST}:${MYSQL_PORT}"; fail=1; }
  tcp_reachable "${CHINA_HOST}" "${REDIS_PORT}" \
    && ok "Redis 端口可达：${CHINA_HOST}:${REDIS_PORT}" \
    || { err "Redis 端口不可达：${CHINA_HOST}:${REDIS_PORT}"; fail=1; }
  (( fail )) && { err "先确认腾讯云 3306/6379 对 47.76.143.111 放行（云安全组）。"; exit 1; }

  warn "跨公网明文传输：确认腾讯云安全组只放行本机 IP，密码非示例值。"
  [[ -z "${SESSION_SECRET}" ]] && \
    warn "SESSION_SECRET 未设置：本机重启后会话失效；多节点建议两端设同一随机串。"

  # 2G 内存构建镜像容易 OOM
  local mem_mb swap_mb
  mem_mb="$(free -m | awk '/^Mem:/{print $2}')"
  swap_mb="$(free -m | awk '/^Swap:/{print $2}')"
  if (( mem_mb < 3000 && swap_mb < 1024 )); then
    warn "内存 ${mem_mb}MB、swap ${swap_mb}MB：本地构建镜像可能 OOM。建议先执行 install-docker.sh（含 4G swap）。"
  fi
}

# ---------------- 网络与目录 ----------------
ensure_network() {
  if docker network ls --format '{{.Name}}' | grep -qx "${SHARED_NETWORK}"; then
    log "共享网络 ${SHARED_NETWORK} 已存在。"
  else
    docker network create "${SHARED_NETWORK}" >/dev/null
    ok "网络 ${SHARED_NETWORK} 已创建。"
  fi
}

ensure_dirs() { mkdir -p "${NEWAPI_DATA_DIR}" "${NEWAPI_LOG_DIR}"; }

# ---------------- 源码与镜像 ----------------
ensure_source() {
  if [[ "${SOURCE_MODE}" == "local" ]]; then
    [[ -f "${SOURCE_DIR}/Dockerfile" && -f "${SOURCE_DIR}/go.mod" ]] || {
      err "SOURCE_MODE=local 但 ${SOURCE_DIR} 缺少 Dockerfile/go.mod。"
      exit 1
    }
    log "SOURCE_MODE=local：使用现有源码 ${SOURCE_DIR}。"
    return 0
  fi
  if [[ -d "${SOURCE_DIR}/.git" ]]; then
    log "拉取最新代码：${REPO_URL}（分支 ${REPO_BRANCH}）..."
    git -C "${SOURCE_DIR}" fetch --quiet origin "+${REPO_BRANCH}:refs/remotes/origin/${REPO_BRANCH}"
    git -C "${SOURCE_DIR}" reset --hard --quiet "origin/${REPO_BRANCH}"
    git -C "${SOURCE_DIR}" clean -fd --quiet
    ok "源码已更新：$(git -C "${SOURCE_DIR}" log -1 --format='%h %s')"
  else
    [[ -d "${SOURCE_DIR}" ]] && rm -rf "${SOURCE_DIR}"
    log "首次克隆：${REPO_URL}（${REPO_BRANCH}）→ ${SOURCE_DIR} ..."
    mkdir -p "$(dirname "${SOURCE_DIR}")"
    git clone --branch "${REPO_BRANCH}" --single-branch --depth 1 --quiet "${REPO_URL}" "${SOURCE_DIR}"
    ok "源码已克隆：$(git -C "${SOURCE_DIR}" log -1 --format='%h %s')"
  fi
}

build_image() {
  log "本地构建镜像 ${NEWAPI_IMAGE}（首次约 8-20 分钟，2G 内存机器偏慢）..."
  docker build --build-arg "GOPROXY=${GOPROXY}" -t "${NEWAPI_IMAGE}" "${SOURCE_DIR}"
  ok "镜像 ${NEWAPI_IMAGE} 构建完成。"
}

# ---------------- 容器生命周期 ----------------
container_exists()  { docker ps -a --format '{{.Names}}' | grep -qx "${NEWAPI_CONTAINER}"; }
container_running() { docker ps    --format '{{.Names}}' | grep -qx "${NEWAPI_CONTAINER}"; }

# 导出旧容器环境变量到临时文件（供 --env-file 回放，保留 LANGFUSE_* 等）
OLD_ENV_FILE=""
cleanup() { if [[ -n "${OLD_ENV_FILE}" ]]; then rm -f "${OLD_ENV_FILE}"; fi; }
trap cleanup EXIT

capture_old_env() {
  if [[ "${PRESERVE_OLD_ENV}" != "true" ]] || ! container_exists; then
    return 0
  fi
  OLD_ENV_FILE="$(mktemp /tmp/.newapi-env.XXXXXX)"
  docker inspect "${NEWAPI_CONTAINER}" \
    --format '{{range .Config.Env}}{{println .}}{{end}}' > "${OLD_ENV_FILE}"
  chmod 600 "${OLD_ENV_FILE}"
  if [[ -s "${OLD_ENV_FILE}" ]]; then
    log "已导出旧容器环境变量（$(wc -l < "${OLD_ENV_FILE}" | tr -d ' ') 项），重建时保留。"
  else
    rm -f "${OLD_ENV_FILE}"; OLD_ENV_FILE=""
  fi
}

create_container() {
  local -a args=()
  args+=("--name" "${NEWAPI_CONTAINER}" "--restart" "always" "--network" "${SHARED_NETWORK}")

  if [[ -n "${DEBUG_BIND}" ]]; then
    args+=("-p" "${DEBUG_BIND}:3000:3000")
  elif [[ -n "${DOMAIN}" ]]; then
    if [[ -n "${INGRESS_PORT}" ]]; then
      args+=("-p" "${INGRESS_PORT}:3000")
    else
      args+=("-p" "127.0.0.1:3000:3000")
    fi
  else
    args+=("-p" "${NEWAPI_PORT}:3000")
  fi

  # 先回放旧环境变量，再用 -e 覆盖关键项（docker run 中 -e 优先于 --env-file）
  [[ -n "${OLD_ENV_FILE}" ]] && args+=("--env-file" "${OLD_ENV_FILE}")

  if [[ -n "${DOMAIN}" ]]; then
    args+=("-e" "SESSION_COOKIE_SECURE=true" "-e" "SESSION_COOKIE_TRUSTED_URL=https://${DOMAIN}")
    [[ -n "${SESSION_SECRET}"  ]] && args+=("-e" "SESSION_SECRET=${SESSION_SECRET}")
    [[ -n "${TRUSTED_PROXIES}" ]] && args+=("-e" "TRUSTED_PROXIES=${TRUSTED_PROXIES}")
  elif [[ -n "${SESSION_SECRET}" ]]; then
    args+=("-e" "SESSION_SECRET=${SESSION_SECRET}")
  fi

  args+=("-e" "SQL_DSN=${sql_dsn}" "-e" "REDIS_CONN_STRING=${redis_conn}" \
         "-e" "NODE_TYPE=${NODE_TYPE}" "-e" "NODE_NAME=${NODE_NAME}" \
         "-e" "BATCH_UPDATE_ENABLED=${BATCH_UPDATE_ENABLED}" "-e" "TZ=${TZ}" \
         "-e" "ERROR_LOG_ENABLED=${ERROR_LOG_ENABLED}" \
         "-v" "${NEWAPI_DATA_DIR}:/data" "-v" "${NEWAPI_LOG_DIR}:/app/logs")

  log "启动 new-api 容器（角色=${NODE_TYPE}，节点=${NODE_NAME}）..."
  docker run -d "${args[@]}" "${NEWAPI_IMAGE}" --log-dir /app/logs >/dev/null
}

wait_healthy() {
  log "等待 new-api 就绪（最多 $((HEALTH_WAIT_ROUNDS * HEALTH_WAIT_INTERVAL)) 秒）..."
  local i=0
  until docker exec "${NEWAPI_CONTAINER}" \
      wget -q -O - http://localhost:3000/api/status 2>/dev/null \
      | grep -q '"success"[[:space:]]*:[[:space:]]*true'; do
    i=$((i + 1))
    if (( i >= HEALTH_WAIT_ROUNDS )); then
      warn "未在预期时间内就绪，最近日志："
      docker logs "${NEWAPI_CONTAINER}" --tail 40 2>&1 || true
      return 1
    fi
    sleep "${HEALTH_WAIT_INTERVAL}"
  done
  ok "new-api 已就绪。"
}

# ---------------- 子命令 ----------------
cmd_start() {
  preflight
  ensure_network
  ensure_dirs

  if container_running; then
    ok "new-api 容器已在运行中，无需重复启动。"
    return 0
  fi

  if container_exists; then
    log "容器已存在但已停止，直接启动..."
    docker start "${NEWAPI_CONTAINER}" >/dev/null
  else
    ensure_source
    build_image
    create_container
  fi

  wait_healthy || return 1
  if [[ -n "${DOMAIN}" ]]; then
    ok "new-api 已启动：https://${DOMAIN}"
  elif [[ -n "${DEBUG_BIND}" ]]; then
    ok "new-api 已启动：http://${DEBUG_BIND}:3000（仅本机）"
  else
    ok "new-api 已启动：http://47.76.143.111:${NEWAPI_PORT}（需云安全组放行 ${NEWAPI_PORT}）"
  fi
}

cmd_stop() {
  if ! container_exists; then
    warn "new-api 容器不存在，无需停止。"
    return 0
  fi
  container_running && { docker stop "${NEWAPI_CONTAINER}" >/dev/null; ok "已停止。"; } \
                     || warn "容器已处于停止状态。"
}

cmd_restart() { cmd_stop; cmd_start; }

cmd_status() {
  if ! container_exists; then
    warn "new-api 容器不存在。"
    return 0
  fi
  echo "---- 源码 ----"
  echo "  仓库 : ${REPO_URL}（分支 ${REPO_BRANCH}，模式 ${SOURCE_MODE}）"
  [[ -d "${SOURCE_DIR}/.git" ]] && \
    echo "  提交 : $(git -C "${SOURCE_DIR}" log -1 --format='%h %s (%cr)' 2>/dev/null)"
  echo "---- 连接目标 ----"
  echo "  MySQL : ${MYSQL_USER}@${CHINA_HOST}:${MYSQL_PORT}/${MYSQL_DB}"
  echo "  Redis : ${REDIS_USER}@${CHINA_HOST}:${REDIS_PORT}"
  echo "  角色   : ${NODE_TYPE}   节点: ${NODE_NAME}   批量更新: ${BATCH_UPDATE_ENABLED}"
  echo "---- 容器 ----"
  docker ps -a --filter "name=^${NEWAPI_CONTAINER}$" \
    --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}'
  if container_running; then
    if docker exec "${NEWAPI_CONTAINER}" wget -q -O - http://localhost:3000/api/status 2>/dev/null \
        | grep -q '"success"[[:space:]]*:[[:space:]]*true'; then
      ok "接口正常响应。"
    else
      warn "接口未正常响应，用 logs 查看。"
    fi
    tcp_reachable "${CHINA_HOST}" "${MYSQL_PORT}" && ok "MySQL 可达。" || warn "MySQL 不可达。"
    tcp_reachable "${CHINA_HOST}" "${REDIS_PORT}" && ok "Redis 可达。" || warn "Redis 不可达。"
  fi
}

cmd_logs() {
  container_exists || { err "new-api 容器不存在。"; exit 1; }
  docker logs -f --tail 200 "${NEWAPI_CONTAINER}"
}

cmd_update() {
  log "更新：拉取最新代码 → 构建镜像 → 重建容器（数据由卷保留，旧环境变量保留）..."
  preflight
  ensure_network
  ensure_dirs

  # 先构建成功再删旧容器：构建失败时旧节点不下线
  ensure_source
  build_image

  capture_old_env
  if container_exists; then
    log "移除旧容器..."
    docker rm -f "${NEWAPI_CONTAINER}" >/dev/null
  fi
  create_container
  wait_healthy || return 1
  ok "new-api 已更新并启动（源码：${REPO_BRANCH}）。"
}

case "${1:-}" in
  start)   cmd_start ;;
  stop)    cmd_stop ;;
  restart) cmd_restart ;;
  status)  cmd_status ;;
  logs)    cmd_logs ;;
  update)  cmd_update ;;
  "") usage ;;
  *) err "未知命令: $1"; usage; exit 1 ;;
esac
