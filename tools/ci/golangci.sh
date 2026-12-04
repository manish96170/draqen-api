#!/bin/sh
# golangci-lint gate: zero findings on the tree, no baseline file, and a self-test that a known finding fails the run.
# GOLANGCI_VERSION is the one pinned version CI installs; the script refuses any other binary.
set -u
want=2.15.0
have=$(golangci-lint --version 2>/dev/null | sed -n 's/^golangci-lint has version \([0-9.]*\) .*/\1/p')
if [ "$have" != "$want" ]; then
  echo "golangci-lint $want required (found '${have:-none}'); install: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$want"
  exit 2
fi
root=$(pwd)
cfg="$root/.golangci.yml"
fail=0
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R tools/ci/testdata/golangci/. "$work/"
out=$(cd "$work/pos" && golangci-lint run --config "$cfg" 2>&1); rc=$?
if [ $rc -ne 1 ] || ! printf '%s\n' "$out" | grep -q errcheck; then echo "golangci fixture: bad file exited $rc, want 1 with errcheck"; fail=1
else echo "golangci fixture: bad file rejected (exit 1, errcheck)"; fi
(cd "$work/neg" && golangci-lint run --config "$cfg" >/dev/null 2>&1); rc=$?
if [ $rc -ne 0 ]; then echo "golangci fixture: clean file exited $rc, want 0"; fail=1; else echo "golangci fixture: clean file accepted"; fi
golangci-lint run || fail=1
exit $fail
