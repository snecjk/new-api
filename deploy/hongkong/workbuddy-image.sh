#!/usr/bin/env bash
set -euo pipefail
umask 077
src=${PANEL_SRC:-"$(cd "$(dirname "$0")/../../.." && pwd)/workbuddy2api-panel"}
rev=7fa2e981538ccc91e25af492f25a7e52fe9e4522
image=workbuddy-hk:$rev
host=root@47.76.143.111
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
if [[ ${REUSE_IMAGE:-0} != 1 ]]; then
  git -C "$src" archive "$rev" -- Dockerfile .dockerignore LICENSE NOTICE changelog.go cmd go.mod go.sum third_party/req internal web scripts/probe_active.py docs/CHANGELOG.md login.sh signin.sh credit.sh ':!**/.env*' ':!**/*.pem' ':!**/*.key' | docker buildx build --platform linux/amd64 --load -t "$image" -
fi
[[ $(docker image inspect "$image" --format '{{.Os}}/{{.Architecture}}') == linux/amd64 ]]
docker save "$image" | gzip -1 > "$tmp/image.gz"
sum=$(shasum -a 256 "$tmp/image.gz" | cut -d' ' -f1)
ssh -o StrictHostKeyChecking=yes "$host" "set -eo pipefail; f=\$(mktemp); trap 'rm -f \"\$f\"' EXIT; cat > \"\$f\"; echo '$sum  '\"\$f\" | sha256sum -c -; docker load -i \"\$f\"; docker image inspect '$image' --format '{{.Architecture}} {{.Id}}'" < "$tmp/image.gz"
