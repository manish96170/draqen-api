#!/bin/sh
# Each bad fixture must make its compiled lint exit 1 and print the expected rule; each clean fixture must exit 0.
# A build failure, a tool error (exit 2) or a missing diagnostic fails the script.
# LINT_SEEDED_BAD overrides the bad-fixture root, LINT_SEEDED_GOOD the clean one (used by the mutation checks).
set -u
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
fail=0
check() { # lint rule
  l=$1; rule=$2
  go build -o "$bin/$l" "./tools/lint/$l" || { echo "$l: build failed"; fail=1; return; }
  bad=${LINT_SEEDED_BAD:-tools/lint/$l/testdata/pos}; good=${LINT_SEEDED_GOOD:-tools/lint/$l/testdata/neg}
  out=$("$bin/$l" -root "$bad" 2>&1); rc=$?
  if [ $rc -ne 1 ]; then echo "$l: bad fixture exited $rc, want 1"; fail=1
  elif ! printf '%s\n' "$out" | grep -q "$rule"; then echo "$l: bad fixture did not report rule $rule"; fail=1
  else echo "$l: bad fixture rejected (exit 1, $rule)"; fi
  "$bin/$l" -root "$good" >/dev/null 2>&1; rc=$?
  if [ $rc -ne 0 ]; then echo "$l: clean fixture exited $rc, want 0"; fail=1; else echo "$l: clean fixture accepted"; fi
}
check tenantctxlint pkg-var-tenant
check cachekeylint key-not-tenantcache
exit $fail
