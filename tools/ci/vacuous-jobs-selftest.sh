#!/bin/sh
# Self-test of vacuous-jobs.sh on throwaway trees. Mutation: VACUOUS_MUTANT=<ignore-expiry|ignore-missing|ignore-stale> runs
# the guard through a sed-weakened copy; the self-test must then FAIL (a mutant that passes is a hole in the test).
set -u
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
guard=$here/vacuous-jobs.sh
case ${VACUOUS_MUTANT:-} in
  ignore-expiry) sed 's/if \[ "\$(echo "\$today".*; then$/if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-missing) sed 's/if \[ -z "\$r" \]; then/if [ -z "$r" ]; then echo "$job=not-run" >> "$out"; continue; fi; if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-fields) sed 's/-ne 4 \]/-lt 0 ]/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  no-escape) sed 's/\$(esc "\(.*\)")::/\1::/;s/::\$(esc "\(.*\)")"$/::\1"/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-negation) sed 's/return !p_not()/return p_not()/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-stale) sed 's/if \[ -n "\$r" \]; then/if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
esac
fail=0
mk() { # name: stub tree (no tagged test, empty dq) or real tree (tagged test, dq with body)
  d=$work/$1; mkdir -p "$d/cmd/dq" "$d/x" "$d/tools/ci"
  if [ "$2" = stub ]; then
    printf 'package main\n\nfunc main() {}\n' > "$d/cmd/dq/main.go"; printf 'package x\n' > "$d/x/a_test.go"
  else
    printf 'package main\n\nfunc main() { run() }\n' > "$d/cmd/dq/main.go"; printf '//go:build integration\n\npackage x\n' > "$d/x/a_test.go"
  fi
}
rows() { printf 'integration-postgres | r | o | %s\ncontract-dq-gen | r | o | %s\n' "$1" "$1"; }
expect() { # name want-rc tree allow today
  VACUOUS_TODAY=$5 sh "$guard" "$3" "$4" >"$work/out" 2>&1; rc=$?
  if [ "$rc" -ne "$2" ]; then echo "FAIL $1: exit $rc want $2"; sed 's/^/  /' "$work/out"; fail=1; else echo "ok   $1"; fi
}
mk stub stub; mk real real
rows 2027-01-31 > "$work/ok.allow"; rows 2026-12-01 > "$work/expired.allow"; : > "$work/empty.allow"
rows 2027-01-31 | head -1 > "$work/half.allow"; printf 'integration-postgres | | o | 2027-01-31\ncontract-dq-gen | r | o | soon\n' > "$work/bad.allow"
mkdir -p "$work/neg/cmd/dq" "$work/neg/testdata" "$work/neg/vendor/m" "$work/neg/x"
printf 'package main\n\nfunc main() {}\n' > "$work/neg/cmd/dq/main.go"
printf '//go:build !integration\n\npackage x\n' > "$work/neg/x/a_test.go"
printf '//go:build integration\n\npackage x\n' > "$work/neg/testdata/b_test.go"
printf '//go:build integration\n\npackage x\n' > "$work/neg/vendor/m/c_test.go"
printf 'integration-postgres | r | o | 2027-01-31 | extra\ncontract-dq-gen | r | o | 2027-01-31\n' > "$work/extra.allow"
printf 'integration-postgres | 100%% done\r | o | 2027-01-31\ncontract-dq-gen | r | o | 2027-01-31\n' > "$work/esc.allow"
tagcase() { # want-rc (0 = satisfiable integration tag so the job is real, 1 = still vacuous without a row) header-lines...
  want=$1; shift; t=$work/tc; rm -rf "$t"; mkdir -p "$t/cmd/dq" "$t/x"
  printf 'package main\n\nfunc main() {}\n' > "$t/cmd/dq/main.go"
  { for l in "$@"; do printf '%s\n' "$l"; done; printf '\npackage x\n'; } > "$t/x/a_test.go"
  expect "tag [$*]" "$want" "$t" "$work/dqonly.allow" 2026-12-05
}
rows 2027-01-31 | tail -1 > "$work/dqonly.allow"
for c in '//go:build integration' '//go:build integration && linux' '//go:build linux && integration' '//go:build (integration || foo) && !windows' '//go:build !windows && (integration)'; do tagcase 0 "$c"; done
for c in '//go:build !integration' '//go:build !(integration)' '//go:build ! integration' '//go:build !(integration || foo)' '//go:build linux' '//go:build integration && !integration' '//go:build !!!integration' '//go:build integration &&' '//go:build integration && windows' '//go:build integration && !linux'; do tagcase 1 "$c"; done
tagcase 0 '// +build integration'; tagcase 1 '// +build !integration'; tagcase 0 '// +build foo integration'; tagcase 1 '// +build integration,foo'
expect "negated, testdata and vendor tags stay vacuous (row required)" 1 "$work/neg" "$work/empty.allow" 2026-12-05
expect "negated, testdata and vendor tags stay vacuous (row present)" 0 "$work/neg" "$work/esc.allow" 2026-12-05
expect "row with an extra | field fails" 1 "$work/stub" "$work/extra.allow" 2026-12-05
expect "vacuous with a valid row passes" 0 "$work/stub" "$work/ok.allow" 2026-12-05
expect "vacuous on the expiry day passes" 0 "$work/stub" "$work/ok.allow" 2027-01-31
expect "vacuous with an expired row fails" 1 "$work/stub" "$work/ok.allow" 2027-02-01
expect "vacuous with a past expiry fails" 1 "$work/stub" "$work/expired.allow" 2026-12-05
expect "vacuous without rows fails" 1 "$work/stub" "$work/empty.allow" 2026-12-05
expect "vacuous with one row missing fails" 1 "$work/stub" "$work/half.allow" 2026-12-05
expect "malformed rows fail" 1 "$work/stub" "$work/bad.allow" 2026-12-05
expect "real checks with stale rows fail" 1 "$work/real" "$work/ok.allow" 2026-12-05
expect "real checks without rows pass" 0 "$work/real" "$work/empty.allow" 2026-12-05
GITHUB_OUTPUT=$work/o VACUOUS_TODAY=2026-12-05 sh "$guard" "$work/stub" "$work/ok.allow" >/dev/null 2>&1
grep -qx 'integration-postgres=not-run' "$work/o" && grep -qx 'contract-dq-gen=not-run' "$work/o" || { echo "FAIL not-run outputs"; fail=1; }
GITHUB_OUTPUT=$work/o2 VACUOUS_TODAY=2026-12-05 sh "$guard" "$work/real" "$work/empty.allow" >/dev/null 2>&1
grep -qx 'integration-postgres=run' "$work/o2" && grep -qx 'contract-dq-gen=run' "$work/o2" || { echo "FAIL run outputs"; fail=1; }
VACUOUS_TODAY=2026-12-05 sh "$guard" "$work/stub" "$work/ok.allow" 2>&1 | grep -q '^::warning' || { echo "FAIL warning annotation"; fail=1; }
VACUOUS_TODAY=2026-12-05 sh "$guard" "$work/stub" "$work/esc.allow" 2>&1 | grep -qF '::warning title=integration-postgres NOT RUN::100%25 done%0D (owner o' || { echo "FAIL warning escaping"; fail=1; }
exit $fail
