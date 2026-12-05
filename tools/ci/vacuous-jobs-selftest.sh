#!/bin/sh
# Self-test of vacuous-jobs.sh on throwaway trees. Mutation: VACUOUS_MUTANT=<ignore-expiry|ignore-missing|ignore-stale|ignore-fields|no-escape|ignore-tag|swallow-error|ignore-mktemp|ignore-comm|ignore-output|ignore-summary|ignore-awk|ignore-say|inherit-goflags|inherit-goenv|ignore-calendar|ignore-duplicate|ignore-sort|ignore-date|ignore-today-format|ignore-expiry-format> runs
# the guard through a sed-weakened copy; the self-test must then FAIL (a mutant that passes is a hole in the test).
set -u
export GOOS=linux GOARCH=arm64 GOTOOLCHAIN=local   # the platform of the CI runner that runs the integration job
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
guard=$here/vacuous-jobs.sh
case ${VACUOUS_MUTANT:-} in
  ignore-expiry) sed 's/if ! \[ "\$today_n" -le "\$exp_n" \] 2>\/dev\/null; then/if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-missing) sed 's/if \[ -z "\$r" \]; then/if [ -z "$r" ]; then echo "$job=not-run" >> "$out"; continue; fi; if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-fields) sed 's/if ! \[ "\$nf" -eq 4 \] 2>\/dev\/null; then/if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  no-escape) sed 's/msg=\$(esc "\(.*\)") || die "awk failed"/msg="\1"/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-tag) sed 's/-tags "\$1"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  inherit-goflags) sed "s/GOFLAGS='' GOENV=off/GOENV=off/" "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  inherit-goenv) sed "s/GOFLAGS='' GOENV=off/GOFLAGS=''/" "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-calendar) sed 's/^  \[ "\$vd_d" -le "\$vd_max" \]$/  true/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  swallow-error) sed 's/\.\/\.\.\.) || return 1/.\/...) || true/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-stale) sed 's/if \[ -n "\$r" \]; then/if false; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-mktemp) sed 's/|| die "mktemp failed"/|| true/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-comm) sed 's/|| die "comm failed"/|| true/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-output) sed 's/ || die "writing GITHUB_OUTPUT failed"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-summary) sed 's/ || die "writing GITHUB_STEP_SUMMARY failed"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-date) sed 's/ || die "date failed"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-today-format) sed '/^valid_date "\$today"/d;s/if ! \[ "\$today_n" -le "\$exp_n" \] 2>\/dev\/null; then/if [ "$today_n" -gt "$exp_n" ]; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-expiry-format) sed 's/ || ! valid_date "\$exp"//;s/if ! \[ "\$today_n" -le "\$exp_n" \] 2>\/dev\/null; then/if [ "$today_n" -gt "$exp_n" ]; then/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-awk) sed 's/ || die "awk failed"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-sort) sed 's/ || die "go list -tags integration failed"//;s/ || die "go list failed"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-say) sed 's/ || die "writing an annotation failed"//' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
  ignore-duplicate) sed '/duplicate or unreadable rows/d;s/g==j {print}/g==j {print; exit}/' "$guard" > "$work/g.sh"; guard=$work/g.sh ;;
esac
fail=0
mk() { # name: stub tree (no tagged test, empty dq) or real tree (tagged test, dq with body)
  d=$work/$1; mkdir -p "$d/cmd/dq" "$d/x" "$d/tools/ci"; printf 'module fx\n\ngo 1.21\n' > "$d/go.mod"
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
printf 'integration-postgres | r | o | 2027-01-31 | extra\ncontract-dq-gen | r | o | 2027-01-31\n' > "$work/extra.allow"
printf 'integration-postgres | 100%% done\r | o | 2027-01-31\ncontract-dq-gen | r | o | 2027-01-31\n' > "$work/esc.allow"
fcase() { # want-rc (0 = go selects an integration-only test so the job is real, 1 = vacuous or failing) relpath content(printf format) [allow [relpath2 content2]]
  want=$1; t=$work/tc; rm -rf "$t"; mkdir -p "$t/cmd/dq" "$t/x" "$t/$(dirname "$2")"
  printf 'module fx\n\ngo 1.21\n' > "$t/go.mod"; printf 'package main\n\nfunc main() {}\n' > "$t/cmd/dq/main.go"
  printf "$3" > "$t/$2"
  if [ -n "${5:-}" ]; then mkdir -p "$t/$(dirname "$5")"; printf "$6" > "$t/$5"; fi
  expect "case $2 with [$(printf '%s' "$3" | sed 's/\\n/ /g;s/\\t/ /g;s/ *package.*//')]${5:+ and $5}" "$want" "$t" "${4:-$work/dqonly.allow}" 2026-12-05
}
rows 2027-01-31 | tail -1 > "$work/dqonly.allow"
T=x/a_test.go; P='\npackage x\n'
for c in 'integration' 'integration && linux' 'linux && integration' 'integration && race' '(integration || foo) && !windows' '!windows && (integration)'; do fcase 0 $T "//go:build $c\n$P"; done
fcase 0 $T "//go:build\tintegration\n$P"
for c in '!integration' '!(integration)' '! integration' '!(integration || foo)' 'linux' 'integration && !integration' '!!!integration' 'integration && windows' 'integration && !linux' 'integration && go1.99'; do fcase 1 $T "//go:build $c\n$P"; done
fcase 1 $T "//go:build integration &&\n$P"; fcase 1 $T "//go:build ((\n$P"
fcase 0 $T "// +build integration\n$P"; fcase 1 $T "// +build !integration\n$P"; fcase 0 $T "// +build foo integration\n$P"; fcase 1 $T "// +build integration,foo\n$P"
fcase 0 $T "// +build integration\n// +build linux\n$P"; fcase 1 $T "// +build linux\n// +build integration,windows\n$P"; fcase 1 $T "// +build integration\n// +build windows\n$P"
fcase 1 $T "/*\n//go:build integration\n*/\n$P"
fcase 1 x/a_windows_test.go "//go:build integration\n$P"; fcase 0 x/a_linux_test.go "//go:build integration\n$P"
fcase 1 _generated/g_test.go "//go:build integration\npackage g\n"; fcase 1 x/testdata/g_test.go "//go:build integration\npackage g\n"
fcase 1 x/a_test.go "//go:build ((\n$P" "$work/ok.allow"   # a go list failure must fail even when a row would excuse vacuity
XT='//go:build integration\npackage x_test\n'
fcase 0 x/a_test.go "$XT"; fcase 1 x/a_test.go '//go:build !integration\npackage x_test\n'
fcase 0 p1/a_test.go 'package p1\n' "$work/dqonly.allow" p2/a_test.go '//go:build integration\npackage p2\n'
fcase 1 p1/a_test.go 'package p1\n' "$work/dqonly.allow" p2/a_test.go 'package p2\n'
fcase 0 p1/a_test.go '//go:build integration\npackage p1\n' "$work/dqonly.allow" p2/a_test.go 'package p2\n'
fcase 1 vendor/m/g_test.go "//go:build integration\npackage g\n"
shim=$work/shim; mkdir -p "$shim"
# the mktemp shim hands out a usable directory but reports failure, so only the exit status check can catch it
printf '#!/bin/sh\nd=$(dirname "$0")/made; mkdir -p "$d"; echo "$d"; exit 1\n' > "$shim/mktemp"
printf '#!/bin/sh\nexit 1\n' > "$shim/comm"; chmod +x "$shim/mktemp" "$shim/comm"
for tool in mktemp comm; do
  mkdir -p "$work/only-$tool"; cp "$shim/$tool" "$work/only-$tool/"
  OLDPATH=$PATH; PATH=$work/only-$tool:$PATH
  expect "failing $tool fails the guard instead of passing" 1 "$work/stub" "$work/ok.allow" 2026-12-05
  PATH=$OLDPATH
done
GITHUB_OUTPUT=$work/nodir/o; export GITHUB_OUTPUT; expect "unwritable GITHUB_OUTPUT fails (not-run)" 1 "$work/stub" "$work/ok.allow" 2026-12-05; unset GITHUB_OUTPUT
GITHUB_OUTPUT=$work/nodir/o; export GITHUB_OUTPUT; expect "unwritable GITHUB_OUTPUT fails (run)" 1 "$work/real" "$work/empty.allow" 2026-12-05; unset GITHUB_OUTPUT
GITHUB_STEP_SUMMARY=$work/nodir/s; export GITHUB_STEP_SUMMARY; expect "unwritable GITHUB_STEP_SUMMARY fails" 1 "$work/stub" "$work/ok.allow" 2026-12-05; unset GITHUB_STEP_SUMMARY
mkdir -p "$work/tmpd"; OLDPATH=$PATH; PATH=$work/only-comm:$PATH; TMPDIR=$work/tmpd; export TMPDIR
sh "$guard" "$work/stub" "$work/ok.allow" >/dev/null 2>&1; PATH=$OLDPATH; unset TMPDIR
[ -z "$(ls -A "$work/tmpd")" ] && echo "ok   temp dir is removed on a failure path" || { echo "FAIL temp dir left behind on a failure path"; fail=1; }
for tool in date-old date-garbage; do mkdir -p "$work/$tool"; done
printf '#!/bin/sh\necho 2020-01-01\nexit 1\n' > "$work/date-old/date"; printf '#!/bin/sh\necho oops\n' > "$work/date-garbage/date"
chmod +x "$work/date-old/date" "$work/date-garbage/date"
# tools that print their normal output and then exit nonzero: a pipeline would hide the status
for tool in awk sort; do
  mkdir -p "$work/late-$tool"; real=$(command -v "$tool")
  printf '#!/bin/sh\n%s "$@"\nexit 1\n' "$real" > "$work/late-$tool/$tool"; chmod +x "$work/late-$tool/$tool"
  OLDPATH=$PATH; PATH=$work/late-$tool:$PATH
  expect "$tool exiting 1 after its output fails the guard" 1 "$work/stub" "$work/ok.allow" 2026-12-05
  PATH=$OLDPATH
done
mkdir -p "$work/late-grep"; printf '#!/bin/sh\nexit 2\n' > "$work/late-grep/grep"; chmod +x "$work/late-grep/grep"
OLDPATH=$PATH; PATH=$work/late-grep:$PATH
expect "grep erroring fails the guard" 1 "$work/stub" "$work/ok.allow" 2026-12-05
PATH=$OLDPATH
for tool in date-old date-garbage; do
  OLDPATH=$PATH; PATH=$work/$tool:$PATH
  expect "$tool shim fails the guard" 1 "$work/stub" "$work/ok.allow" ""
  PATH=$OLDPATH
done
for e in 2027-13-45 20270131 2027-01-31x soon 2027-1-31; do
  rows $e > "$work/malformed.allow"; expect "malformed expiry $e fails" 1 "$work/stub" "$work/malformed.allow" 2026-12-05
done
expect "malformed today fails" 1 "$work/stub" "$work/ok.allow" 2026-12-5
VACUOUS_TODAY=2026-12-05 sh "$guard" "$work/stub" "$work/ok.allow" >&- 2>/dev/null; rc=$?
if [ "$rc" -eq 1 ]; then echo "ok   closed stdout fails the guard"; else echo "FAIL closed stdout: exit $rc want 1"; fail=1; fi
{ rows 2027-01-31; printf 'integration-postgres | r2 | o | 2026-12-01\n'; } > "$work/dup.allow"
{ printf 'integration-postgres | r2 | o | 2026-12-01\n'; rows 2027-01-31; } > "$work/dup2.allow"
expect "valid row followed by an expired duplicate fails" 1 "$work/stub" "$work/dup.allow" 2026-12-05
expect "expired row followed by a valid duplicate fails" 1 "$work/stub" "$work/dup2.allow" 2026-12-05
expect "duplicate row for a job that can run fails" 1 "$work/real" "$work/dup.allow" 2026-12-05
# hermetic go list: the caller's GOFLAGS and go env file must not leak in (a tagged test must still count as real)
# -tags on the go list command line already beats a GOFLAGS -tags, so GOFLAGS=-mod=bogus (go list would fail on it) proves the
# environment is really neutralised
mkdir -p "$work/goenv"
for how in tags flags env envtags; do
  case $how in
    tags) GOFLAGS=-tags=integration; export GOFLAGS ;;
    flags) GOFLAGS=-mod=bogus; export GOFLAGS ;;
    env) printf 'GOFLAGS=-mod=bogus\n' > "$work/goenv/env"; GOENV=$work/goenv/env; export GOENV ;;
    envtags) printf 'GOFLAGS=-tags=integration\n' > "$work/goenv/env"; GOENV=$work/goenv/env; export GOENV ;;
  esac
  fcase 0 x/a_test.go "//go:build integration\n$P"
  fcase 1 x/a_test.go "//go:build !integration\n$P"
  fcase 1 x/a_test.go "package x\n"
  unset GOFLAGS GOENV
done
for e in 2027-02-29 2027-02-30 2027-04-31 2100-02-29 2027-06-31 2027-11-31; do
  rows $e > "$work/cal.allow"; expect "impossible calendar expiry $e fails" 1 "$work/stub" "$work/cal.allow" 2026-12-05
done
for e in 2028-02-29 2000-02-29 2027-02-28 2027-04-30 2027-12-31; do
  rows $e > "$work/cal.allow"; expect "real calendar expiry $e passes" 0 "$work/stub" "$work/cal.allow" 1999-12-05
done
expect "impossible calendar today fails" 1 "$work/stub" "$work/ok.allow" 2027-02-29
rows 2028-12-31 > "$work/late.allow"; expect "leap day as today passes" 0 "$work/stub" "$work/late.allow" 2028-02-29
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
