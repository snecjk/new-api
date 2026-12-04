#!/usr/bin/env bash
#
# restore-dns.sh
#
# 把 Cloudflare DNS 记录回滚到「直连源站 IP」。用于把域名从 Cloudflare Tunnel
# 切回原来的 A 记录——隧道出问题、或备案接通后想直连阿里云时使用。
#
# 两种用法：
#
#   1) 从备份文件还原（推荐）
#      ./restore-dns.sh from-backup --zone <zoneId> --records backup.json [--only litemall.asia,www.litemall.asia]
#
#   2) 直接指定单条记录还原
#      ./restore-dns.sh set --zone <zoneId> --name litemall.asia \
#          --type A --content 140.143.183.34 --record-id <id> [--proxied false]
#
# 需要环境变量 CF_API_TOKEN（Cloudflare API Token，需 Zone.DNS Edit 权限）。
#
# 备份怎么做（切隧道之前务必先做）：
#   ./restore-dns.sh backup --zone <zoneId> --out litemall-dns.json
#
set -euo pipefail

API="https://api.cloudflare.com/client/v4"

log()  { echo -e "\033[34m[*]\033[0m $*"; }
ok()   { echo -e "\033[32m[OK]\033[0m $*"; }
warn() { echo -e "\033[33m[WARN]\033[0m $*"; }
err()  { echo -e "\033[31m[ERROR]\033[0m $*" >&2; }

need_token() {
  if [[ -z "${CF_API_TOKEN:-}" ]]; then
    err "缺少环境变量 CF_API_TOKEN"
    err "  export CF_API_TOKEN=<Cloudflare API Token>"
    err "token 需要 Zone → DNS → Edit 权限"
    exit 1
  fi
}

api() { # api <method> <path> [data]
  local method="$1" path="$2" data="${3:-}"
  if [[ -n "$data" ]]; then
    curl -sS -X "$method" "${API}${path}" \
      -H "Authorization: Bearer ${CF_API_TOKEN}" \
      -H "Content-Type: application/json" \
      --data "$data"
  else
    curl -sS -X "$method" "${API}${path}" \
      -H "Authorization: Bearer ${CF_API_TOKEN}"
  fi
}

# 提取 JSON 字段（不依赖 jq）
jget() { python3 -c "import json,sys;d=json.load(sys.stdin);print(eval(sys.argv[1]))" "$1" 2>/dev/null; }

cmd_backup() {
  local zone="" out=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --zone) zone="$2"; shift 2 ;;
      --out)  out="$2";  shift 2 ;;
      *) err "未知参数：$1"; exit 1 ;;
    esac
  done
  [[ -n "$zone" && -n "$out" ]] || { err "用法：$0 backup --zone <zoneId> --out <file>"; exit 1; }
  need_token

  log "拉取 zone ${zone} 的全部 DNS 记录..."
  local resp
  resp="$(api GET "/zones/${zone}/dns_records?per_page=500")"
  if [[ "$(echo "$resp" | jget "d['success']")" != "True" ]]; then
    err "拉取失败：$(echo "$resp" | jget "d.get('errors')")"
    exit 1
  fi
  echo "$resp" | python3 -m json.tool > "$out"
  ok "已备份到 ${out}"
  echo "$resp" | python3 -c "
import json,sys
for r in json.load(sys.stdin)['result']:
    if r['type'] in ('A','AAAA','CNAME'):
        print('  %-28s %-6s %-42s proxied=%s' % (r['name'], r['type'], r['content'][:42], r['proxied']))
"
}

cmd_from_backup() {
  local zone="" records="" only=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --zone)    zone="$2";    shift 2 ;;
      --records) records="$2"; shift 2 ;;
      --only)    only="$2";    shift 2 ;;
      *) err "未知参数：$1"; exit 1 ;;
    esac
  done
  [[ -n "$zone" && -n "$records" ]] || {
    err "用法：$0 from-backup --zone <zoneId> --records <file> [--only name1,name2]"
    exit 1
  }
  need_token
  [[ -f "$records" ]] || { err "备份文件不存在：$records"; exit 1; }

  if [[ -n "$only" ]]; then
    log "按 --only 过滤，只还原：${only}"
  else
    log "把备份里的 A/AAAA/CNAME 记录逐条 PUT 回 Cloudflare..."
  fi
  echo
  warn "这会覆盖同名记录的当前值（例如把隧道 CNAME 改回原 A 记录）。"
  read -r -p "确认继续？[y/N] " ans
  [[ "$ans" =~ ^[Yy]$ ]] || { log "已取消。"; exit 0; }

  python3 - "$records" "$only" > /tmp/restore_plan.$$.txt <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
only={n.strip() for n in sys.argv[2].split(',') if n.strip()}
for r in d['result']:
    if r['type'] not in ('A','AAAA','CNAME'):
        continue
    if only and r['name'] not in only:
        continue
    print('%s\t%s\t%s\t%s\t%s' % (r['id'], r['name'], r['type'], r['content'], str(r['proxied']).lower()))
PY

  if [[ ! -s /tmp/restore_plan.$$.txt ]]; then
    rm -f /tmp/restore_plan.$$.txt
    err "没有匹配的记录（检查 --only 里的名字是否与备份一致）。"
    exit 1
  fi

  while IFS=$'\t' read -r id name type content proxied; do
    [[ -z "$id" ]] && continue
    local body resp
    body="$(python3 -c "import json,sys;print(json.dumps({'type':sys.argv[2],'name':sys.argv[1],'content':sys.argv[3],'proxied':sys.argv[4]=='true'}))" "$name" "$type" "$content" "$proxied")"
    resp="$(api PUT "/zones/${zone}/dns_records/${id}" "$body")"
    if [[ "$(echo "$resp" | jget "d['success']")" == "True" ]]; then
      ok "${name} → ${type} ${content} (proxied=${proxied})"
    else
      err "${name} 还原失败：$(echo "$resp" | jget "d.get('errors')")"
    fi
  done < /tmp/restore_plan.$$.txt
  rm -f /tmp/restore_plan.$$.txt

  echo
  log "复核（权威 NS）："
  sleep 3
  while IFS=$'\t' read -r id name type content proxied; do
    [[ -z "$name" ]] && continue
    printf '  %-28s ' "$name"
    dig +short "$name" A 2>/dev/null | tr '\n' ' '
    echo
  done < /tmp/restore_plan.$$.txt
  rm -f /tmp/restore_plan.$$.txt
}

cmd_set() {
  local zone="" name="" type="" content="" rid="" proxied="false"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --zone)     zone="$2";     shift 2 ;;
      --name)     name="$2";     shift 2 ;;
      --type)     type="$2";     shift 2 ;;
      --content)  content="$2";  shift 2 ;;
      --record-id) rid="$2";     shift 2 ;;
      --proxied)  proxied="$2";  shift 2 ;;
      *) err "未知参数：$1"; exit 1 ;;
    esac
  done
  [[ -n "$zone" && -n "$name" && -n "$type" && -n "$content" && -n "$rid" ]] || {
    err "用法：$0 set --zone <zoneId> --name <fqdn> --type A --content <ip> --record-id <id> [--proxied false]"
    exit 1
  }
  need_token

  local body resp
  body="$(python3 -c "import json,sys;print(json.dumps({'type':sys.argv[2],'name':sys.argv[1],'content':sys.argv[3],'proxied':sys.argv[4]=='true'}))" "$name" "$type" "$content" "$proxied")"
  log "还原 ${name} → ${type} ${content}"
  resp="$(api PUT "/zones/${zone}/dns_records/${rid}" "$body")"
  if [[ "$(echo "$resp" | jget "d['success']")" == "True" ]]; then
    ok "已还原。"
    sleep 2
    printf '  当前解析：'; dig +short "$name" A 2>/dev/null | tr '\n' ' '; echo
  else
    err "失败：$(echo "$resp" | jget "d.get('errors')")"
    exit 1
  fi
}

case "${1:-}" in
  backup)      shift; cmd_backup "$@" ;;
  from-backup) shift; cmd_from_backup "$@" ;;
  set)         shift; cmd_set "$@" ;;
  *)
    cat <<EOF
用法：
  $0 backup      --zone <zoneId> --out <file>
  $0 from-backup --zone <zoneId> --records <file> [--only name1,name2]
  $0 set         --zone <zoneId> --name <fqdn> --type A --content <ip> --record-id <id> [--proxied false]

需要：export CF_API_TOKEN=<token>（Zone.DNS Edit 权限）

示例（把 litemall.asia 切回腾讯云直连）：
  export CF_API_TOKEN=xxx
  $0 set --zone 2162dda6c8e808ac705e7f705fa15922 \\
     --name litemall.asia --type A --content 140.143.183.34 \\
     --record-id 845c34aa257be96a4a459ebdab4deff7 --proxied false
EOF
    exit 1 ;;
esac
