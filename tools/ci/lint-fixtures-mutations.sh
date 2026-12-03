#!/bin/sh
# Mutation check of lint-fixtures.sh: every mutation below must make the script fail, and the lints that load types must exit 2
# (not 0 or 1) on a broken GOFLAGS. Prints the kill list; exits 1 when a mutation survives.
set -u
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
real=$(command -v go)
printf '#!/bin/sh\nif [ "$1" = env ] && [ "${2:-}" = GOVERSION ]; then echo go1.20.0; exit 0; fi\nexec "%s" "$@"\n' "$real" > "$tmp/go"
chmod +x "$tmp/go"
survived=0
kill() { # name command...; the script must fail
  n=$1; shift
  if "$@" >/dev/null 2>&1; then echo "SURVIVED  $n"; survived=1; else echo "killed    $n"; fi
}
dir() { case $1 in tenantctxlint|cachekeylint) echo tools/lint/$1/testdata;; *) echo tools/ci/testdata/$1;; esac; }
for l in tenantctxlint cachekeylint lockorderlint neonlint; do
  d=$(dir $l)
  kill "$l: clean fixture used as the bad one" env LINT_ONLY=$l LINT_SEEDED_BAD=$d/neg sh tools/ci/lint-fixtures.sh
  kill "$l: bad fixture used as the clean one" env LINT_ONLY=$l LINT_SEEDED_GOOD=$d/pos sh tools/ci/lint-fixtures.sh
  kill "$l: nonexistent bad root" env LINT_ONLY=$l LINT_SEEDED_BAD=$tmp/none sh tools/ci/lint-fixtures.sh
  kill "$l: nonexistent clean root" env LINT_ONLY=$l LINT_SEEDED_GOOD=$tmp/none sh tools/ci/lint-fixtures.sh
  kill "$l: toolchain below the go.mod floor" env LINT_ONLY=$l PATH="$tmp:$PATH" sh tools/ci/lint-fixtures.sh
  kill "$l: broken GOFLAGS" env LINT_ONLY=$l GOFLAGS=-nosuchflag sh tools/ci/lint-fixtures.sh
  go build -o "$tmp/$l" "./tools/lint/$l" || { echo "$l: build failed"; survived=1; continue; }
  GOFLAGS=-nosuchflag "$tmp/$l" -root . >/dev/null 2>&1; rc=$?
  if [ $rc -eq 2 ]; then echo "killed    $l: exits 2 on a broken GOFLAGS"; else echo "SURVIVED  $l: exit $rc on a broken GOFLAGS, want 2"; survived=1; fi
done
kill "generated-code check keeps the removed rows" env LINT_COPY_ROWS=1 sh tools/ci/gen-absent-check.sh
exit $survived
