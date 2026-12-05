#!/usr/bin/env bash
# Lambda zip size budgets (F00-U24, ci-cd.md): lambda (api) <= 25 MiB, worker <= 20 MiB, scheduler <= 10 MiB.
# Usage: tools/ci/zipsize.sh [dir]   (dir holds <function>.zip, default bin). A missing zip fails: a budget on nothing is not a check.
set -euo pipefail
dir="${1:-bin}"
mib=$((1024 * 1024))
fail=0
for entry in lambda:25 worker:20 scheduler:10; do
  fn="${entry%%:*}"
  budget=$((${entry##*:} * mib))
  zip="$dir/$fn.zip"
  if [ ! -f "$zip" ]; then
    echo "zipsize: $zip is missing" >&2
    fail=1
    continue
  fi
  size=$(wc -c <"$zip" | tr -d ' ')
  if [ "$size" -gt "$budget" ]; then
    echo "zipsize: $fn.zip is $size bytes, budget $budget" >&2
    fail=1
  else
    echo "zipsize: $fn.zip $size bytes (budget $budget)"
  fi
done
exit "$fail"
