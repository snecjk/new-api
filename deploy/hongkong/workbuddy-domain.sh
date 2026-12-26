#!/usr/bin/env bash
set -euo pipefail
umask 077
cd /data/caddy
host=hk-workbuddy2api.litemall.asia
ip=${ADMIN_IP:-${SSH_CONNECTION%% *}}
python3 -c 'import ipaddress,sys;sys.exit(not ipaddress.ip_address(sys.argv[1]).is_global)' "$ip"
exec 9>.wb-lock
flock -n 9
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cat > "$tmp/site" <<SITE
# BEGIN workbuddy-hk
$host {
    @blocked {
        not remote_ip $ip
        not path /v1/*
    }
    redir / /panel/ 302
    respond @blocked 403
    reverse_proxy workbuddy-hk:7863
}
# END workbuddy-hk
SITE
sed '/^# BEGIN workbuddy-hk$/,/^# END workbuddy-hk$/d' Caddyfile > "$tmp/base"
if grep -Fq "$host" "$tmp/base" || ! grep -Fq 'hk.litemall.asia {' "$tmp/base"; then echo conflict; exit 1; fi
if grep -q '^# BEGIN workbuddy-hk$' Caddyfile; then
  grep -qx '# END workbuddy-hk' Caddyfile || exit 1
fi
cat "$tmp/base" "$tmp/site" > "$tmp/new"
docker exec -i caddy caddy validate --adapter caddyfile --config - < "$tmp/new" >/dev/null
cmp -s "$tmp/new" Caddyfile && { echo unchanged; exit 0; }
backup=Caddyfile.pre-wb-$(date +%s)
cp -p Caddyfile "$backup"
echo "backup=$backup"
reload(){ docker exec caddy caddy reload --config /etc/caddy/Caddyfile; }
restore(){ cat "$backup" > Caddyfile; reload; }
trap restore ERR
cat "$tmp/new" > Caddyfile
reload
curl -fsS --max-time 10 --resolve hk.litemall.asia:443:127.0.0.1 https://hk.litemall.asia/api/status -o /dev/null
for i in {1..30}; do
  if [[ $(curl -s --max-time 4 --resolve "$host:443:127.0.0.1" -o /dev/null -w '%{http_code}' "https://$host/v1/models") == 401 ]]; then
    echo 'TLS OK'
    exit 0
  fi
  sleep 2
done
false
