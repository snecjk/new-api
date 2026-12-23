#!/usr/bin/env bash
#
# install-docker.sh  (香港节点 / hongkong)
#
# 在香港服务器上一键安装：
#   1. Docker CE + docker compose 插件 + buildx（RHEL 系走 dnf/yum，Debian 系走 apt）
#   2. git（deploy-newapi.sh 从 fork 克隆源码并本地 docker build，需要它）
#   3. 启动并开机自启 docker 守护进程
#   4.（推荐）配置 swap —— 本机 2G 内存在容器内编译 Go 前端+后端时容易 OOM
#   5.（可选）把指定用户加入 docker 组
#
# 与 deploy/overseas/install-docker.sh 的差异：
#   - 香港机是 Alibaba Cloud Linux 3（RHEL 系 / el8 兼容），yum 源缺 docker-ce，
#     需显式加 docker-ce 仓库并固定 releasever（该发行版 $releasever=3，docker 无对应目录）
#   - 新增 swap 配置：2G 内存本地构建镜像会 OOM，默认加 4G swap
#   - 不装 Redis/MySQL：香港节点复用腾讯云 140.143.183.34 上已有的 MySQL+Redis
#
# 用法（在香港服务器上）：
#   sudo bash install-docker.sh
#   sudo DOCKER_GROUP_USER=root SWAP_SIZE_MB=4096 bash install-docker.sh
#
# 目标服务器（香港）：47.76.143.111   SSH 端口 22
#
# 需要以 root 身份运行。

set -euo pipefail

# ---------------- 可配置项（均支持环境变量覆盖）----------------
# Docker 源根地址（不含 /linux/<distro>）。国内阿里云镜像对香港可达且快。
DOCKER_APT_MIRROR="${DOCKER_APT_MIRROR:-https://mirrors.aliyun.com/docker-ce}"
DOCKER_YUM_MIRROR="${DOCKER_YUM_MIRROR:-https://mirrors.aliyun.com/docker-ce}"
# RHEL 系 docker-ce 仓库的 releasever：该机器是 alinux3（平台 al8），
# 官方/镜像均无 /centos/3 目录，必须固定成 8。
DOCKER_YUM_RELEASEVER="${DOCKER_YUM_RELEASEVER:-8}"
# Docker Hub 镜像加速：香港直连 Docker Hub 正常，默认留空。
DOCKER_REGISTRY_MIRROR="${DOCKER_REGISTRY_MIRROR:-}"
# swap 文件大小（MB），0=不配置。2G 内存本地构建 new-api 镜像建议 >=4096。
SWAP_SIZE_MB="${SWAP_SIZE_MB:-4096}"
SWAP_FILE="${SWAP_FILE:-/swapfile}"
# 可选：把该用户加入 docker 组
DOCKER_GROUP_USER="${DOCKER_GROUP_USER:-}"
# ----------------------------------------

log()  { echo -e "\033[34m[$(date '+%H:%M:%S')]\033[0m $*"; }
ok()   { echo -e "\033[32m[OK]\033[0m $*"; }
warn() { echo -e "\033[33m[WARN]\033[0m $*"; }
err()  { echo -e "\033[31m[ERROR]\033[0m $*" >&2; }

if [[ $EUID -ne 0 ]]; then
  err "请以 root 身份运行：sudo bash $0"
  exit 1
fi

if [[ -x /usr/bin/apt-get ]]; then
  PKG_MGR="apt"
elif command -v dnf >/dev/null 2>&1; then
  PKG_MGR="dnf"
elif command -v yum >/dev/null 2>&1; then
  PKG_MGR="yum"
else
  err "仅支持 Debian/Ubuntu(apt) 或 RHEL/CentOS/Alinux(dnf/yum)，当前系统不支持。"
  exit 1
fi

# ---------------- 0. swap ----------------
# 2G 内存机器在容器内同时跑 bun 前端构建 + Go 编译，极易被 OOM killer 杀掉；
# 有 swap 会慢但能完成。已存在任何 swap 则跳过。
ensure_swap() {
  if [[ "${SWAP_SIZE_MB}" == "0" ]]; then
    warn "SWAP_SIZE_MB=0，跳过 swap 配置。2G 内存本地构建镜像可能 OOM。"
    return 0
  fi
  if swapon --show 2>/dev/null | grep -q .; then
    ok "已存在 swap，跳过："
    swapon --show
    return 0
  fi
  if [[ -f "${SWAP_FILE}" ]]; then
    log "检测到 ${SWAP_FILE}，直接启用..."
    chmod 600 "${SWAP_FILE}"
    mkswap "${SWAP_FILE}" >/dev/null
  else
    log "创建 ${SWAP_SIZE_MB}MB swap 文件 ${SWAP_FILE} ..."
    # fallocate 在部分文件系统（overlay/xfs 某些挂载）上不可用，dd 兜底
    if ! fallocate -l "${SWAP_SIZE_MB}M" "${SWAP_FILE}" 2>/dev/null; then
      dd if=/dev/zero of="${SWAP_FILE}" bs=1M count="${SWAP_SIZE_MB}" status=none
    fi
    chmod 600 "${SWAP_FILE}"
    mkswap "${SWAP_FILE}" >/dev/null
  fi
  swapon "${SWAP_FILE}"
  grep -q "^${SWAP_FILE} " /etc/fstab || echo "${SWAP_FILE} none swap sw 0 0" >> /etc/fstab
  ok "swap 已启用：$(swapon --show | tail -1)"
}

# ---------------- 1. Docker ----------------
install_docker() {
  if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    ok "已检测到可用 Docker：$(docker --version)"
    return 0
  fi

  log "安装 Docker（包管理器：${PKG_MGR}）..."
  if [[ "${PKG_MGR}" == "apt" ]]; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -y
    apt-get install -y ca-certificates curl gnupg lsb-release
    install -m 0755 -d /etc/apt/keyrings
    rm -f /etc/apt/keyrings/docker.gpg
    curl -fsSL "${DOCKER_APT_MIRROR}/linux/ubuntu/gpg" \
      | gpg --dearmor --yes -o /etc/apt/keyrings/docker.gpg
    chmod a+r /etc/apt/keyrings/docker.gpg
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] \
${DOCKER_APT_MIRROR}/linux/ubuntu $(. /etc/os-release; echo "$VERSION_CODENAME") stable" \
      > /etc/apt/sources.list.d/docker.list
    apt-get update -y
    apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  else
    # RHEL 系：系统自带仓库通常没有 docker-ce；显式加 docker-ce 仓库并把
    # releasever 固定为 DOCKER_YUM_RELEASEVER（alinux3 的 $releasever=3，镜像里没有该目录）。
    cat > /etc/yum.repos.d/docker-ce.repo <<REPO
[docker-ce-stable]
name=Docker CE Stable - \$basearch
baseurl=${DOCKER_YUM_MIRROR}/linux/centos/${DOCKER_YUM_RELEASEVER}/\$basearch/stable
enabled=1
gpgcheck=1
gpgkey=${DOCKER_YUM_MIRROR}/linux/centos/gpg
REPO
    # 提供 docker 命令所需的依赖（部分精简镜像缺 iproute/tar 等）
    "${PKG_MGR}" install -y yum-utils device-mapper-persistent-data lvm2 libcgroup tar >/dev/null 2>&1 || true
    "${PKG_MGR}" install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
  fi

  systemctl enable --now docker
  systemctl is-active --quiet docker || systemctl start docker
  ok "Docker 安装完成：$(docker --version)"
}

# 可选：Docker Hub 加速
config_registry_mirror() {
  [[ -z "${DOCKER_REGISTRY_MIRROR}" ]] && return 0
  mkdir -p /etc/docker
  if ! grep -q "${DOCKER_REGISTRY_MIRROR}" /etc/docker/daemon.json 2>/dev/null; then
    cat > /etc/docker/daemon.json <<JSON
{"registry-mirrors":["${DOCKER_REGISTRY_MIRROR}"]}
JSON
    systemctl restart docker
    ok "已配置 Docker Hub 加速：${DOCKER_REGISTRY_MIRROR}"
  fi
}

# ---------------- 2. git ----------------
ensure_git() {
  if command -v git >/dev/null 2>&1; then
    ok "已检测到 git：$(git --version)"
    return 0
  fi
  log "安装 git（deploy-newapi.sh 从 fork 克隆源码需要）..."
  if [[ "${PKG_MGR}" == "apt" ]]; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -y && apt-get install -y git
  else
    "${PKG_MGR}" install -y git
  fi
  ok "git 安装完成：$(git --version)"
}

# ---------------- 3. 自检 ----------------
verify() {
  log "自检中..."
  docker version >/dev/null 2>&1 || {
    err "docker 守护进程无响应：systemctl status docker / journalctl -u docker --tail 100"
    exit 1
  }
  ok "docker 守护进程正常（$(docker --version | awk '{print $3}' | tr -d ',')）。"
  docker compose version >/dev/null 2>&1 \
    && ok "docker compose 插件就绪。" \
    || warn "docker compose 插件未就绪（部署不强依赖）。"
  command -v git >/dev/null 2>&1 \
    && ok "git 就绪：$(git --version)" \
    || warn "git 未就绪，deploy-newapi.sh 无法克隆源码。"

  log "端到端冒烟：docker run --rm hello-world ..."
  if docker run --rm hello-world >/dev/null 2>&1; then
    ok "hello-world 运行成功（daemon + 拉取 + 运行 全链路正常）。"
  else
    warn "hello-world 未跑通（多为 Docker Hub 拉取抖动）。deploy-newapi.sh 本地构建时才拉基础镜像。"
  fi
}

ensure_swap
install_docker
config_registry_mirror
ensure_git

if [[ -n "${DOCKER_GROUP_USER}" ]]; then
  if id "${DOCKER_GROUP_USER}" >/dev/null 2>&1; then
    usermod -aG docker "${DOCKER_GROUP_USER}"
    ok "用户 ${DOCKER_GROUP_USER} 已加入 docker 组（重新登录后免 sudo）。"
  else
    warn "用户 ${DOCKER_GROUP_USER} 不存在，跳过。"
  fi
fi

verify

cat <<EOF

================ Docker + git 安装完成 ================
香港机  ：47.76.143.111（SSH 22）
系统    ：$(. /etc/os-release; echo "$PRETTY_NAME")
CPU/内存：$(nproc) 核 / $(free -m | awk '/^Mem:/{print $2}') MB
Swap    ：$(swapon --show 2>/dev/null | tail -1 || echo 无)
Docker  ：$(docker --version 2>/dev/null)
Compose ：$(docker compose version 2>/dev/null || echo 未安装)
Git     ：$(git --version 2>/dev/null)

下一步——上传并启动 new-api（复用腾讯云 140.143.183.34 的 MySQL+Redis）：
  scp deploy/hongkong/deploy-newapi.sh root@47.76.143.111:~/deploy-newapi.sh
  ssh root@47.76.143.111 'sudo bash ~/deploy-newapi.sh start'
（详见 deploy/hongkong/deploy-newapi.md）
========================================
EOF
