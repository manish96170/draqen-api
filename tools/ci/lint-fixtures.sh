#!/bin/sh
# Each bad fixture must make its compiled lint exit 1 and print the expected rule; each clean fixture must exit 0.
# A build failure, a tool error (exit 2), a missing diagnostic or a Go toolchain below the go.mod floor fails the script.
# Selectors exist only for lint-fixtures-mutations.sh: with the --mutation argument, LINT_ONLY limits the run to one known lint,
# LINT_SEEDED_BAD overrides the bad-fixture root and LINT_SEEDED_GOOD the clean one. Without it any selector is an error, and all
# four lints must be accounted for, so an inherited variable cannot weaken the CI gate.
set -u
mutation=0; [ "${1:-}" != --mutation ] || mutation=1
if [ "$mutation" != 1 ] && [ -n "${LINT_ONLY:-}${LINT_SEEDED_BAD:-}${LINT_SEEDED_GOOD:-}" ]; then
  echo "LINT_ONLY, LINT_SEEDED_BAD and LINT_SEEDED_GOOD are only for the mutation run (--mutation)"; exit 1
fi
case "${LINT_ONLY:-}" in ""|tenantctxlint|cachekeylint|lockorderlint|neonlint) ;; *) echo "unknown LINT_ONLY '$LINT_ONLY'"; exit 1;; esac
ran=0
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
fail=0
floor=$(sed -n 's/^go \([0-9][0-9.]*\)$/\1/p' go.mod | head -n 1)
have=$(go env GOVERSION 2>/dev/null | sed 's/^go//')
if [ -z "$floor" ] || [ -z "$have" ] || [ "$(printf '%s\n%s\n' "$floor" "$have" | sort -V | head -n 1)" != "$floor" ]; then
  echo "toolchain: go '$have' is below the go.mod floor '$floor' (or unreadable)"; exit 1
fi
check() { # lint rule fixture-dir (testdata/pos and testdata/neg of the lint, or tools/ci/testdata/<lint>/{pos,neg})
  l=$1; rule=$2; dir=$3
  [ -z "${LINT_ONLY:-}" ] || [ "$LINT_ONLY" = "$l" ] || return 0
  ran=$((ran+1))
  go build -o "$bin/$l" "./tools/lint/$l" || { echo "$l: build failed"; fail=1; return; }
  bad=${LINT_SEEDED_BAD:-$dir/pos}; good=${LINT_SEEDED_GOOD:-$dir/neg}
  out=$("$bin/$l" -root "$bad" 2>&1); rc=$?
  if [ $rc -ne 1 ]; then echo "$l: bad fixture exited $rc, want 1"; fail=1
  elif ! printf '%s\n' "$out" | grep -q "$rule"; then echo "$l: bad fixture did not report rule $rule"; fail=1
  else echo "$l: bad fixture rejected (exit 1, $rule)"; fi
  "$bin/$l" -root "$good" >/dev/null 2>&1; rc=$?
  if [ $rc -ne 0 ]; then echo "$l: clean fixture exited $rc, want 0"; fail=1; else echo "$l: clean fixture accepted"; fi
}
check tenantctxlint pkg-var-tenant tools/lint/tenantctxlint/testdata
check cachekeylint key-not-tenantcache tools/lint/cachekeylint/testdata
check lockorderlint 'lockorder: after-sync' tools/ci/testdata/lockorderlint
check neonlint 'neon: session-level SET' tools/ci/testdata/neonlint
want=4; [ -z "${LINT_ONLY:-}" ] || want=1
[ "$ran" -eq "$want" ] || { echo "ran $ran lint checks, want $want"; fail=1; }
exit $fail
