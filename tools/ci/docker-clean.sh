#!/bin/sh
# Remove only what this repo's tests started: containers named dq-* or labelled draqen-testkit*, then, when the Docker disk is above
# 80 percent, dangling anonymous volumes (64-hex names). Never a broad prune. Safe on shared daemons.
for f in "name=^dq-" "label=draqen-testkit=1" "label=draqen-testkit-pkg=1"; do
  docker ps -aq --filter "$f" | xargs -r docker rm -fv
done
use=$(df -P /var/lib/docker 2>/dev/null || df -P /)
use=$(printf '%s\n' "$use" | awk 'NR==2 {gsub("%","",$5); print $5}')
if [ "${use:-0}" -gt 80 ]; then
  docker volume ls -qf dangling=true | grep -E '^[0-9a-f]{64}$' | xargs -r docker volume rm
fi
docker system df
