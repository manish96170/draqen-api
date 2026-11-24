#!/bin/sh
# Lists dangling ANONYMOUS Docker volumes: unattached AND carrying Docker's own label com.docker.volume.anonymous.
# A name pattern is never used: a user may name a volume with 64 hex characters. Dry run unless CONFIRM=1.
# Never runs `docker volume prune` or `system prune`.
before=$(docker volume ls -q | wc -l | tr -d ' ')
ids=""
for v in $(docker volume ls -q -f dangling=true); do
  if docker volume inspect -f '{{json .Labels}}' "$v" 2>/dev/null | grep -q '"com.docker.volume.anonymous"'; then
    ids="$ids $v"
  fi
done
n=0
for v in $ids; do
  n=$((n + 1))
  if [ "$CONFIRM" = "1" ]; then docker volume rm "$v" >/dev/null || echo "failed to remove $v" >&2; else echo "would remove $v"; fi
done
after=$(docker volume ls -q | wc -l | tr -d ' ')
if [ "$CONFIRM" = "1" ]; then mode=removed; else mode="dry-run (set CONFIRM=1 to delete)"; fi
echo "volumes before=$before anonymous-dangling=$n after=$after mode=$mode"
