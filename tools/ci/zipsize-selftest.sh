#!/usr/bin/env bash
# The size check fails on an oversized zip and on a missing one, and passes within budget.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
for fn in lambda worker scheduler; do head -c 1000 /dev/zero >"$tmp/$fn.zip"; done
"$here/zipsize.sh" "$tmp" >/dev/null || { echo "zipsize-selftest: a zip within budget must pass" >&2; exit 1; }
head -c $((10 * 1024 * 1024 + 1)) /dev/zero >"$tmp/scheduler.zip"
if "$here/zipsize.sh" "$tmp" >/dev/null 2>&1; then echo "zipsize-selftest: an oversized scheduler zip must fail" >&2; exit 1; fi
head -c 1000 /dev/zero >"$tmp/scheduler.zip"
head -c $((20 * 1024 * 1024 + 1)) /dev/zero >"$tmp/worker.zip"
if "$here/zipsize.sh" "$tmp" >/dev/null 2>&1; then echo "zipsize-selftest: an oversized worker zip must fail" >&2; exit 1; fi
head -c 1000 /dev/zero >"$tmp/worker.zip"
rm "$tmp/lambda.zip"
if "$here/zipsize.sh" "$tmp" >/dev/null 2>&1; then echo "zipsize-selftest: a missing zip must fail" >&2; exit 1; fi
head -c $((25 * 1024 * 1024 + 1)) /dev/zero >"$tmp/lambda.zip"
if "$here/zipsize.sh" "$tmp" >/dev/null 2>&1; then echo "zipsize-selftest: an oversized lambda zip must fail" >&2; exit 1; fi
echo "zipsize-selftest: ok"
