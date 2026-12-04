#!/bin/sh
# Mutation check of lint-fixtures.sh and gen-absent-check.sh. Each lint first passes an unmutated baseline in this environment
# (a broken toolchain fails the run). Every mutation must then fail with its own expected diagnostic, not merely a nonzero exit.
# The lints that load types must exit 2 on a broken GOFLAGS. Prints the kill list; exits 1 when a mutation survives.
set -u
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
real=$(command -v go)
printf '#!/bin/sh\nif [ "$1" = env ] && [ "${2:-}" = GOVERSION ]; then echo go1.20.0; exit 0; fi\nexec "%s" "$@"\n' "$real" > "$tmp/go"
chmod +x "$tmp/go"
survived=0
kill() { # name pattern command...; must fail and print pattern
  n=$1; p=$2; shift 2
  out=$("$@" 2>&1); rc=$?
  if [ $rc -eq 0 ]; then echo "SURVIVED  $n"; survived=1
  elif ! printf '%s\n' "$out" | grep -q "$p"; then echo "SURVIVED  $n (failed without '$p')"; survived=1
  else echo "killed    $n"; fi
}
dir() { case $1 in tenantctxlint|cachekeylint) echo tools/lint/$1/testdata;; *) echo tools/ci/testdata/$1;; esac; }
kill "selector without --mutation is refused" 'only for the mutation run' env LINT_ONLY=neonlint sh tools/ci/lint-fixtures.sh
kill "LINT_MUTATION=1 does not unlock the selector" 'only for the mutation run' env LINT_MUTATION=1 LINT_ONLY=tenantctxlint sh tools/ci/lint-fixtures.sh
kill "LINT_MUTATION=1 does not unlock make lint-fixtures" 'only for the mutation run' env LINT_MUTATION=1 LINT_ONLY=tenantctxlint make lint-fixtures
kill "unknown LINT_ONLY is refused" 'unknown LINT_ONLY' env LINT_ONLY=nosuchlint sh tools/ci/lint-fixtures.sh --mutation
for l in tenantctxlint cachekeylint lockorderlint neonlint; do
  d=$(dir $l)
  if ! base=$(LINT_ONLY=$l sh tools/ci/lint-fixtures.sh --mutation 2>&1) || ! printf '%s\n' "$base" | grep -q 'clean fixture accepted'; then
    echo "BASELINE  $l: unmutated fixture run fails here: $base"; survived=1; continue
  fi
  kill "$l: clean fixture used as the bad one" 'bad fixture exited 0, want 1' env LINT_ONLY=$l LINT_SEEDED_BAD=$d/neg sh tools/ci/lint-fixtures.sh --mutation
  kill "$l: bad fixture used as the clean one" 'clean fixture exited 1, want 0' env LINT_ONLY=$l LINT_SEEDED_GOOD=$d/pos sh tools/ci/lint-fixtures.sh --mutation
  kill "$l: nonexistent bad root" 'bad fixture exited 2, want 1' env LINT_ONLY=$l LINT_SEEDED_BAD=$tmp/none sh tools/ci/lint-fixtures.sh --mutation
  kill "$l: nonexistent clean root" 'clean fixture exited 2, want 0' env LINT_ONLY=$l LINT_SEEDED_GOOD=$tmp/none sh tools/ci/lint-fixtures.sh --mutation
  kill "$l: toolchain below the go.mod floor" 'below the go.mod floor' env LINT_ONLY=$l PATH="$tmp:$PATH" sh tools/ci/lint-fixtures.sh --mutation
  kill "$l: broken GOFLAGS" "$l: build failed" env LINT_ONLY=$l GOFLAGS=-nosuchflag sh tools/ci/lint-fixtures.sh --mutation
  go build -o "$tmp/$l" "./tools/lint/$l" || { echo "$l: build failed"; survived=1; continue; }
  GOFLAGS=-nosuchflag "$tmp/$l" -root . >/dev/null 2>&1; rc=$?
  if [ $rc -eq 2 ]; then echo "killed    $l: exits 2 on a broken GOFLAGS"; else echo "SURVIVED  $l: exit $rc on a broken GOFLAGS, want 2"; survived=1; fi
done
# Type errors are a tool error (exit 2) whatever the allow file holds, so rows can no longer turn the exit code; the invariant
# that remains is that the allow file holds no row, which the check must see on the tree it runs the lints on.
kill "generated-code check sees allow rows added to the copy" 'unanalysed.allow holds 2 row(s), want 0' env LINT_COPY_ROWS=1 sh tools/ci/gen-absent-check.sh
kill "neonlint exits 0 while the catalogue is absent" 'neonlint, catalogue absent: exit 0, want 2' env LINT_ABSENT_MUTANT=neonlint:0 sh tools/ci/gen-absent-check.sh
for l in cachekeylint tenantctxlint neonlint; do
  kill "$l: unrelated exit 2 while the catalogue is absent" "$l: output does not name the ungenerated package" env LINT_ABSENT_MUTANT=$l:2 sh tools/ci/gen-absent-check.sh
done
kill "loader mutations script rejects a broken toolchain" 'BASELINE' env GOFLAGS=-nosuchflag sh tools/ci/lint-loaders-mutations.sh
exit $survived
