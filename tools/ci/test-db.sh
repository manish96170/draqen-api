#!/bin/sh
# make test-db: the dbtest and eventcat suites. With SHARDS and SHARD set, only shard SHARD of SHARDS (tools/dbshard):
# whole packages run in one go test, a package split by test (split.txt) gets one go test per part with -run.
set -eu
flags="-race -tags dbtest,eventcat -count=1 -p 2 -timeout ${DBTEST_TIMEOUT:-35m}"
if [ -z "${SHARD:-}" ]; then
  # shellcheck disable=SC2086
  exec go test $flags ./...
fi
plan=$(go run ./tools/dbshard -n "$SHARDS" -i "$SHARD")
whole=$(printf '%s\n' "$plan" | grep -v "$(printf '\t')" || true)
printf '%s\n' "$plan" | sed 's/^/dbshard: /'
rc=0
# shellcheck disable=SC2086
[ -z "$whole" ] || go test $flags $whole || rc=1
printf '%s\n' "$plan" | grep "$(printf '\t')" | while IFS="$(printf '\t')" read -r pkg re; do
  # shellcheck disable=SC2086
  go test $flags -run "$re" "$pkg" || echo "$pkg" >> "${TMPDIR:-/tmp}/dbshard-failed.$$"
done
if [ -e "${TMPDIR:-/tmp}/dbshard-failed.$$" ]; then rc=1; rm -f "${TMPDIR:-/tmp}/dbshard-failed.$$"; fi
exit $rc
