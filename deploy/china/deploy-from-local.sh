#!/usr/bin/env bash
#
# deploy-from-local.sh
#
# 在【本地机器】上把当前分支的源码部署到服务器：本地打包 → 上传 → 服务器本机
# docker build → 用旧容器的原始配置重建 new-api → 重启 caddy → 健康检查。
# 服务器无需能访问 GitHub（与 deploy-newapi.sh 的 git 拉取模式互为备选）。
#
# 为什么这样重建：直接 docker run 一套默认参数会丢掉现有容器的 LANGFUSE_* 等
# 环境变量、端口映射和挂载。本脚本先把旧容器 docker inspect 导出成 runargs，
# 重建时原样回放，环境变量经 --env-file 注入（不落明文到命令行）。
#
# 用法（在本地仓库根目录）：
#   bash deploy/china/deploy-from-local.sh deploy       # 打包+上传+构建+重建+验证
#   bash deploy/china/deploy-from-local.sh rollback     # 回滚到上一次 deploy 前的镜像与配置
#   bash deploy/china/deploy-from-local.sh status       # 容器状态 + 健康检查
#   bash deploy/china/deploy-from-local.sh logs         # 跟随日志（Ctrl-C 退出）
#   bash deploy/china/deploy-from-local.sh images       # 列出服务器上的 new-api 镜像
#
# 服务器说明：
#   121.41.113.239   杭州（阿里云 cn-hangzhou），new-api 主节点，登录用户 root（默认目标）
#   47.76.143.111    香港，new-api 从节点，登录用户 root
#   140.143.183.34   腾讯云，只运行 MySQL 与 Redis（两个节点共用的数据库），不部署 new-api
#                    （该机器上的 SSH 用户是 ubuntu，仅用于排查数据库问题）
#
# 常用覆盖（环境变量）：
#   SSH_USER=root SSH_HOST=121.41.113.239 SSH_PORT=22
#   SSH_PASSWORD=...        # 仅密码登录的机器用；建议改用密钥
#   SSH_PROXY='nc -X 5 -x 127.0.0.1:7897 %h %p'   # 跨境线路被墙时走本地代理
#   IMAGE_REPO=new-api-custom CONTAINER=new-api CADDY_CONTAINER=caddy
#   GOPROXY=https://goproxy.cn,direct
#   VERIFY_DOMAIN=www.litemall.asia     # 额外做一次公网 HTTPS 检查
#
# 只更新 new-api 容器：不停止、不修改 mysql8 / redis6 / caddy 以外的服务。

set -euo pipefail

# ---------------- 可配置项（均支持环境变量覆盖）----------------
SSH_USER="${SSH_USER:-root}"
SSH_HOST="${SSH_HOST:-121.41.113.239}"
SSH_PORT="${SSH_PORT:-22}"
SSH_PROXY="${SSH_PROXY:-}"
SSH_PASSWORD="${SSH_PASSWORD:-}"

CONTAINER="${CONTAINER:-new-api}"
CADDY_CONTAINER="${CADDY_CONTAINER:-caddy}"
IMAGE_REPO="${IMAGE_REPO:-new-api-custom}"
REMOTE_SRC_DIR="${REMOTE_SRC_DIR:-}"                  # 空=远端 $HOME/new-api-src
BACKUP_BASE="${BACKUP_BASE:-/data/new-api/image-updates}"
GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
VERIFY_DOMAIN="${VERIFY_DOMAIN:-}"
HEALTH_ROUNDS="${HEALTH_ROUNDS:-60}"
HEALTH_INTERVAL="${HEALTH_INTERVAL:-2}"
REPO_DIR="${REPO_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"
# ------------------------------------------------------------

log()  { echo -e "\033[34m[$(date '+%H:%M:%S')]\033[0m $*"; }
ok()   { echo -e "\033[32m[OK]\033[0m $*"; }
warn() { echo -e "\033[33m[WARN]\033[0m $*"; }
err()  { echo -e "\033[31m[ERROR]\033[0m $*" >&2; }

# ---------------- 本地 SSH 准备 ----------------
SSH_ARGS=(-p "${SSH_PORT}" -o StrictHostKeyChecking=accept-new -o ConnectTimeout=15)
[[ -n "${SSH_PROXY}" ]] && SSH_ARGS+=(-o "ProxyCommand=${SSH_PROXY}")
SSH_TARGET="${SSH_USER}@${SSH_HOST}"

ASKPASS_FILE=""
cleanup() { if [[ -n "${ASKPASS_FILE}" ]]; then rm -f "${ASKPASS_FILE}"; fi; }
trap cleanup EXIT

setup_auth() {
  if [[ -z "${SSH_PASSWORD}" ]]; then
    return 0
  fi
  ASKPASS_FILE="$(mktemp /tmp/.deploy-askpass.XXXXXX)"
  {
    printf '#!/bin/sh\n'
    printf "cat <<'PWEOD'\n%s\nPWEOD\n" "${SSH_PASSWORD}"
  } > "${ASKPASS_FILE}"
  chmod 700 "${ASKPASS_FILE}"
  export SSH_ASKPASS="${ASKPASS_FILE}" SSH_ASKPASS_REQUIRE=force DISPLAY=:0
}

require_local() {
  local t
  for t in ssh tar git; do
    command -v "${t}" >/dev/null 2>&1 || { err "本地缺少 ${t}"; exit 1; }
  done
}

# ---------------- 远端执行入口 ----------------
# 把脚本从 stdin 送到远端 bash，参数经环境变量前缀注入（值均无空格或已用单引号包裹）。
run_remote() {
  local mode="$1"
  shift
  local v
  for v in "${IMAGE:-}" "${PKG:-}" "${REMOTE_SRC_DIR}" "${CONTAINER}" "${CADDY_CONTAINER}" \
           "${BACKUP_BASE}" "${GOPROXY}" "${ROLLBACK_DIR:-}"; do
    if [[ "${v}" == *"'"* ]]; then
      err "参数值不能包含单引号：${v}"
      exit 1
    fi
  done
  ssh "${SSH_ARGS[@]}" "${SSH_TARGET}" \
    "MODE='${mode}' IMAGE='${IMAGE:-}' PKG='${PKG:-}' SRC='${REMOTE_SRC_DIR}' \
CONTAINER='${CONTAINER}' CADDY='${CADDY_CONTAINER}' BACKUP_BASE='${BACKUP_BASE}' \
GOPROXY='${GOPROXY}' ROLLBACK_DIR='${ROLLBACK_DIR:-}' HEALTH_ROUNDS='${HEALTH_ROUNDS}' \
HEALTH_INTERVAL='${HEALTH_INTERVAL}' bash -s" <<'REMOTE'
set -euo pipefail

rlog()  { printf '\033[34m[%s]\033[0m %s\n' "$(date '+%H:%M:%S')" "$*"; }
rok()   { printf '\033[32m[OK]\033[0m %s\n' "$*"; }
rwarn() { printf '\033[33m[WARN]\033[0m %s\n' "$*"; }
rerr()  { printf '\033[31m[ERROR]\033[0m %s\n' "$*" >&2; }

SRC="${SRC:-$HOME/new-api-src}"
BACKUP_BASE="${BACKUP_BASE:-/data/new-api/image-updates}"

command -v docker >/dev/null 2>&1 || { rerr "远端未安装 docker"; exit 1; }
DOCKER="docker"
if ! docker info >/dev/null 2>&1; then
  if sudo -n docker info >/dev/null 2>&1; then
    DOCKER="sudo -n docker"
  else
    rerr "无法访问 docker（需要 root 或 docker 组）"
    exit 1
  fi
fi

container_exists() { $DOCKER ps -a --format '{{.Names}}' | grep -qx "${CONTAINER}"; }

# 把旧容器的运行参数导出成可回放的 runargs / cmd / env
capture_current() {
  local criteria="$1"
  local c="${CONTAINER}"
  local name restart network
  mkdir -p "${criteria}" 2>/dev/null || {
    criteria="$HOME/.newapi-deploy/$(date -u +%Y%m%dT%H%M%SZ)"
    mkdir -p "${criteria}"
  }
  chmod 700 "${criteria}"
  $DOCKER inspect "${c}" > "${criteria}/inspect.json"
  $DOCKER inspect -f '{{.Image}}' "${c}" > "${criteria}/image"
  $DOCKER inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "${c}" > "${criteria}/env"
  $DOCKER inspect -f '{{range .Config.Cmd}}{{println .}}{{end}}' "${c}" > "${criteria}/cmd" || true
  chmod 600 "${criteria}/inspect.json" "${criteria}/image" "${criteria}/env" "${criteria}/cmd"

  name="$($DOCKER inspect -f '{{.Name}}' "${c}" | sed 's#^/##')"
  restart="$($DOCKER inspect -f '{{.HostConfig.RestartPolicy.Name}}' "${c}")"
  network="$($DOCKER inspect -f '{{.HostConfig.NetworkMode}}' "${c}")"

  {
    printf -- '--name\n%s\n' "${name}"
    if [[ -n "${restart}" && "${restart}" != "no" ]]; then
      printf -- '--restart\n%s\n' "${restart}"
    fi
    if [[ -n "${network}" && "${network}" != "default" && "${network}" != "bridge" ]]; then
      printf -- '--network\n%s\n' "${network}"
    fi
    # 端口映射：ip:hostPort:containerPort/proto（ip 为空时省略）
    $DOCKER inspect -f \
      '{{range $p, $b := .HostConfig.PortBindings}}{{range $b}}{{if .HostIp}}{{.HostIp}}:{{end}}{{.HostPort}}:{{$p}}{{"\n"}}{{end}}{{end}}' \
      "${c}" | awk 'NF {print "-p"; print}'
    # 挂载：绑定挂载用宿主机路径，具名卷用卷名
    $DOCKER inspect -f \
      '{{range .Mounts}}{{if eq .Type "bind"}}{{.Source}}:{{.Destination}}{{else}}{{.Name}}:{{.Destination}}{{end}}:{{if .RW}}rw{{else}}ro{{end}}{{"\n"}}{{end}}' \
      "${c}" | awk 'NF {print "-v"; print}'
    printf -- '--env-file\n%s\n' "${criteria}/env"
  } > "${criteria}/runargs"
  chmod 600 "${criteria}/runargs"
  printf '%s\n' "${criteria}"
}

recreate_from() {
  local image="$1" bk="$2"
  # 用 while read 而非 mapfile：远端可能是 bash 4.x，但 keep 写法在旧 bash/不同实现下也稳
  local -a args=() cmd=()
  local line
  while IFS= read -r line; do
    [[ -n "${line}" ]] && args+=("${line}")
  done < "${bk}/runargs"
  if [[ -s "${bk}/cmd" ]]; then
    while IFS= read -r line; do
      [[ -n "${line}" ]] && cmd+=("${line}")
    done < "${bk}/cmd"
  fi
  rlog "重建容器 ${CONTAINER}（镜像 ${image}，参数取自 ${bk}）..."
  if container_exists; then
    $DOCKER rm -f "${CONTAINER}" >/dev/null
  fi
  if (( ${#cmd[@]} )); then
    $DOCKER run -d "${args[@]}" "${image}" "${cmd[@]}" >/dev/null
  else
    $DOCKER run -d "${args[@]}" "${image}" >/dev/null
  fi
  rok "容器已重建。"
}

wait_healthy() {
  rlog "等待 /api/status 就绪（最多 $((HEALTH_ROUNDS * HEALTH_INTERVAL)) 秒）..."
  local i=0
  until $DOCKER exec "${CONTAINER}" \
      wget -q -O - http://localhost:3000/api/status 2>/dev/null \
      | grep -q '"success"[[:space:]]*:[[:space:]]*true'; do
    i=$((i + 1))
    if (( i >= HEALTH_ROUNDS )); then
      rwarn "new-api 未在预期时间内就绪，最近日志："
      $DOCKER logs "${CONTAINER}" --tail 40 || true
      return 1
    fi
    sleep "${HEALTH_INTERVAL}"
  done
  rok "new-api 已就绪。"
}

restart_caddy() {
  if $DOCKER ps --format '{{.Names}}' | grep -qx "${CADDY}"; then
    rlog "重启 ${CADDY} 刷新上游 IP 缓存..."
    $DOCKER restart "${CADDY}" >/dev/null
    rok "${CADDY} 已重启。"
  fi
}

case "${MODE}" in
  deploy)
    [[ -n "${PKG}" && -f "${PKG}" ]] || { rerr "源码包不存在：${PKG}"; exit 1; }

    rlog "解压源码到 ${SRC} ..."
    rm -rf "${SRC}"
    mkdir -p "${SRC}"
    tar -xzf "${PKG}" -C "${SRC}"
    rm -f "${PKG}"
    [[ -f "${SRC}/Dockerfile" && -f "${SRC}/go.mod" ]] || { rerr "源码缺少 Dockerfile/go.mod"; exit 1; }
    rok "源码已就位。"

    TS="$(date -u +%Y%m%dT%H%M%SZ)"
    if container_exists; then
      rlog "备份当前容器配置..."
      BK="$(capture_current "${BACKUP_BASE}/${TS}")"
      rok "配置快照：${BK}"
      rwarn "旧镜像 id 已记录，rollback 时用它重建：$(cat "${BK}/image")"
    else
      rerr "${CONTAINER} 容器不存在；首次部署请用 deploy/china/deploy-newapi.sh start"
      exit 1
    fi

    rlog "构建镜像 ${IMAGE}（服务器本机构建，首次约 5-15 分钟）..."
    $DOCKER build --build-arg "GOPROXY=${GOPROXY}" -t "${IMAGE}" "${SRC}"
    rok "镜像 ${IMAGE} 构建完成。"

    recreate_from "${IMAGE}" "${BK}"
    wait_healthy
    restart_caddy
    rok "部署完成：${IMAGE}（配置快照 ${BK}）"
    ;;

  rollback)
    if [[ -n "${ROLLBACK_DIR}" ]]; then
      BK="${ROLLBACK_DIR}"
    else
      BK="$(ls -1d "${BACKUP_BASE}"/*/ 2>/dev/null | sort | tail -1)"
      BK="${BK%/}"
    fi
    [[ -n "${BK}" && -f "${BK}/runargs" && -f "${BK}/image" ]] || { rerr "找不到可回滚的快照"; exit 1; }
    IMG="$(cat "${BK}/image")"
    $DOCKER image inspect "${IMG}" >/dev/null 2>&1 || { rerr "回滚镜像不存在：${IMG}"; exit 1; }
    rlog "回滚到 ${BK}"
    recreate_from "${IMG}" "${BK}"
    wait_healthy
    restart_caddy
    rok "已回滚到 ${IMG}"
    ;;

  status)
    $DOCKER ps -a --filter "name=^${CONTAINER}$" --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}\t{{.Ports}}'
    if $DOCKER ps --format '{{.Names}}' | grep -qx "${CONTAINER}"; then
      if $DOCKER exec "${CONTAINER}" wget -q -O - http://localhost:3000/api/status 2>/dev/null \
          | grep -q '"success"[[:space:]]*:[[:space:]]*true'; then
        rok "接口正常响应。"
      else
        rwarn "接口未正常响应，用 logs 查看。"
      fi
      rlog "配置快照：$(ls -1d "${BACKUP_BASE}"/*/ 2>/dev/null | wc -l | tr -d ' ') 份（${BACKUP_BASE}）"
    fi
    ;;

  logs)
    exec $DOCKER logs -f --tail 200 "${CONTAINER}"
    ;;

  images)
    $DOCKER images "${IMAGE:-new-api-custom}" --format 'table {{.Repository}}:{{.Tag}}\t{{.ID}}\t{{.CreatedSince}}\t{{.Size}}'
    ;;

  *)
    rerr "未知模式：${MODE}"
    exit 1
    ;;
esac
REMOTE
}

# ---------------- 本地命令 ----------------
cmd_deploy() {
  local sha dirty image pkg tmp
  sha="$(git -C "${REPO_DIR}" rev-parse --short HEAD)"
  if [[ -n "$(git -C "${REPO_DIR}" status --porcelain)" ]]; then
    dirty="-dirty"
    warn "工作区有未提交改动，镜像 tag 加 -dirty 以区分（源码按当前工作区打包）。"
  else
    dirty=""
  fi
  image="${IMAGE_REPO}:${sha}${dirty}"
  IMAGE="${image}"

  tmp="$(mktemp -d /tmp/new-api-src.XXXXXX)"
  pkg="${tmp}/new-api-src.tar.gz"
  log "打包 ${REPO_DIR}（排除 .git/.env*/node_modules 等）..."
  tar -czf "${pkg}" \
    --exclude='./.git' --exclude='./.claude' --exclude='./.agents' --exclude='./.github' \
    --exclude='./.idea' --exclude='./.vscode' \
    --exclude='./web/node_modules' --exclude='./web/dist' --exclude='./node_modules' \
    --exclude='./.env' --exclude='./.env.*' --exclude='./.env.local' --exclude='./.env.server' \
    --exclude='./data' --exclude='./logs' --exclude='./bin' --exclude='./one-api.db' \
    --exclude='./.local-tests' --exclude='./SESSION_SUMMARY.md' --exclude='./new-api' \
    --exclude='./electron' --exclude='./openspec' --exclude='./docs' \
    --exclude='*.exe' --exclude='*.log' \
    -C "${REPO_DIR}" .
  ok "源码包 $(du -h "${pkg}" | cut -f1)：${pkg}"

  PKG="/tmp/new-api-src-${sha}${dirty}.tar.gz"
  log "上传到 ${SSH_TARGET}:${PKG} ..."
  ssh "${SSH_ARGS[@]}" "${SSH_TARGET}" "cat > '${PKG}'" < "${pkg}"
  rm -rf "${tmp}"

  run_remote deploy
  verify_public
}

# 如果配置了 VERIFY_DOMAIN，额外做一次公网 HTTPS 检查
verify_public() {
  if [[ -z "${VERIFY_DOMAIN}" ]]; then
    return 0
  fi
  log "公网验证 https://${VERIFY_DOMAIN}/api/status ..."
  if curl -fsS --max-time 20 "https://${VERIFY_DOMAIN}/api/status" >/dev/null; then
    ok "公网入口正常。"
  else
    warn "公网入口检查失败（容器已就绪，检查 caddy/安全组/域名解析）。"
    return 1
  fi
}

cmd_rollback() {
  ROLLBACK_DIR="${1:-}"
  run_remote rollback
  verify_public
}

cmd_status() { run_remote status; }
cmd_logs()   { run_remote logs; }
cmd_images() { IMAGE="${IMAGE_REPO}"; run_remote images; }

usage() {
  cat <<EOF
用法: bash $0 <command>

命令:
  deploy     打包当前分支源码 → 上传 → 服务器本机构建 → 按旧容器配置重建 → 重启 caddy
  rollback   回滚到上一次 deploy 前的镜像与容器配置（可选：指定快照目录）
  status     查看容器状态与接口健康
  logs       跟随容器日志（Ctrl-C 退出）
  images     列出服务器上的 ${IMAGE_REPO} 镜像

目标: ${SSH_TARGET}:${SSH_PORT}  容器: ${CONTAINER}  镜像仓库: ${IMAGE_REPO}
EOF
}

case "${1:-deploy}" in
  ""|-h|--help)    usage; exit 0 ;;
esac

require_local
setup_auth

case "${1:-deploy}" in
  deploy)          cmd_deploy ;;
  rollback)        cmd_rollback "${2:-}" ;;
  status)          cmd_status ;;
  logs)            cmd_logs ;;
  images)          cmd_images ;;
  *) err "未知命令: $1"; usage; exit 1 ;;
esac
