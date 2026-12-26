#!/usr/bin/env bash
# Run on HK after image import. No public ports.
set -euo pipefail
umask 077
base=/data/workbuddy-hk
name=workbuddy-hk
image=workbuddy-hk:7fa2e981538ccc91e25af492f25a7e52fe9e4522
docker image inspect "$image" >/dev/null
docker network inspect newapi-net >/dev/null
if [[ ! -e $base ]]; then
  mkdir -m700 "$base"
  install -d -m700 -o 10001 -g 10001 "$base/auths" "$base/data"
  printf '{"listen":":7863","api_key":"%s","auth_dir":"/app/auths","state_file":"/app/data/state.json"}\n' "$(openssl rand -hex 32)" > "$base/config.json"
  chown 10001:10001 "$base/config.json"
fi
python3 -c 'import json,sys; k=json.load(open(sys.argv[1])).get("api_key");sys.exit(not isinstance(k,str) or not k.strip() or k=="test_key")' "$base/config.json"
old=
if docker inspect "$name" >/dev/null 2>&1; then
  [[ $(docker inspect -f '{{index .Config.Labels "managed-by"}}' "$name") == new-api-hk ]]
  old=$name-$(date +%s)
  docker rename "$name" "$old"
  docker stop "$old" >/dev/null
fi
rollback(){
  docker rm -f "$name" >/dev/null 2>&1 || :
  if [[ -n $old ]]; then docker rename "$old" "$name"; docker start "$name"; fi
}
trap rollback ERR
docker run -d --name "$name" --label managed-by=new-api-hk --network newapi-net \
  --cpus 1 --memory 512m --memory-swap 512m --restart unless-stopped \
  --health-cmd 'wget -qO- http://127.0.0.1:7863/readyz || exit 1' --health-interval 10s \
  -v "$base/config.json:/app/config.json" -v "$base/auths:/app/auths" -v "$base/data:/app/data" \
  "$image" -config /app/config.json >/dev/null
for i in {1..30}; do
  if [[ $(docker inspect -f '{{.State.Health.Status}}' "$name") == healthy ]]; then
    ip=$(docker inspect -f '{{(index .NetworkSettings.Networks "newapi-net").IPAddress}}' "$name")
    code=$(curl --noproxy '*' -sS --max-time 4 -o /dev/null -w '%{http_code}' "http://$ip:7863/v1/models")
    [[ $code == 401 || $code == 403 ]]
    echo "ready; anonymous=$code; previous=$old"
    exit 0
  fi
  sleep 1
done
echo 'Readiness failed' >&2
false
