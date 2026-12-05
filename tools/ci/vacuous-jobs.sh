#!/bin/sh
# Guard for CI jobs that cannot verify anything yet. Usage: vacuous-jobs.sh [repo-root] [allow-file]
# A job is vacuous when its precondition is absent: integration-postgres needs a test file that carries the integration
# build tag; contract-dq-gen needs a cmd/dq that is more than an empty main(). Vacuous and documented in the allow file
# (not expired): warning, summary "NOT RUN", output <job>=not-run (the workflow then skips the job). Vacuous and not
# documented or expired: exit 1. Not vacuous but a row exists: exit 1 (remove the row). Otherwise output <job>=run.
# VACUOUS_TODAY=YYYY-MM-DD overrides the date (self-test). Outputs go to $GITHUB_OUTPUT and $GITHUB_STEP_SUMMARY when set.
# No -e on purpose: every job must be evaluated and all failures reported in one run; failures accumulate in $fail.
set -u
root=${1:-.}
allow=${2:-$root/tools/ci/vacuous-jobs.allow}
die() { echo "::error::$1" >&2; exit 1; }
# Every check below fails closed: a command that errors must never read as "not vacuous" or "not expired".
# No pipelines anywhere in this script: a pipeline reports only its last command's status, so data goes in through
# here-documents or arguments and each command's own status is checked.
valid_date() { # a real calendar date: YYYY-MM-DD with month lengths and leap years
  grep -Eq '^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])$' <<EOF || return 1
$1
EOF
  vd_y=${1%%-*}; vd_r=${1#*-}; vd_m=${vd_r%%-*}; vd_d=${vd_r#*-}
  while [ "${vd_y#0}" != "$vd_y" ]; do vd_y=${vd_y#0}; done; vd_y=${vd_y:-0}   # no leading zeros: they read as octal
  vd_m=${vd_m#0}; vd_d=${vd_d#0}
  case $vd_m in
    4|6|9|11) vd_max=30 ;;
    2) if [ $((vd_y % 4)) -eq 0 ] && { [ $((vd_y % 100)) -ne 0 ] || [ $((vd_y % 400)) -eq 0 ]; }; then vd_max=29; else vd_max=28; fi ;;
    *) vd_max=31 ;;
  esac
  [ "$vd_d" -le "$vd_max" ]
}
date_num() { d_rest=${1#*-}; printf '%s%s%s' "${1%%-*}" "${d_rest%%-*}" "${d_rest#*-}"; }   # 2027-01-31 -> 20270131
if [ -n "${VACUOUS_TODAY:-}" ]; then today=$VACUOUS_TODAY; else today=$(date -u +%Y-%m-%d) || die "date failed"; fi
valid_date "$today" || die "today is not a YYYY-MM-DD date: $today"
today_n=$(date_num "$today") || die "date_num failed"
out=${GITHUB_OUTPUT:-/dev/null}
sum=${GITHUB_STEP_SUMMARY:-/dev/null}
fail=0
tmp=
trap '[ -z "$tmp" ] || rm -rf "$tmp"' EXIT
[ -f "$allow" ] || die "allow file $allow missing"
# stdout carries the annotations; say fails when they cannot be written, so a closed or full stdout cannot read as success
say() { printf '%s\n' "$1"; }
body=$(grep -v '^[[:space:]]*#' "$allow"); rc=$?   # grep status 1 only means "no non-comment line"
[ "$rc" -le 1 ] || die "reading the allow file failed"

# *_test.go files go selects: prints one absolute path per line. The flags mirror the integration-postgres job
# (go test -race -tags=integration ./...); go itself decides build constraints, filename suffixes, testdata and vendor.
# The environment is made hermetic: GOFLAGS (for example -tags=integration) and the go env file must not change either list,
# and each call names its tag set explicitly (the untagged list uses the unused tag "none").
test_files() { # tag-set; status is go list's, not sort's
  out=$(cd "$root" && CGO_ENABLED=1 GOFLAGS='' GOENV=off go list -race -tags "$1" \
    -f '{{$d := .Dir}}{{range .TestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}' ./...) || return 1
  LC_ALL=C sort <<EOF
$out
EOF
}

is_vacuous() { # job -> 0 when its precondition is absent
  case $1 in
    integration-postgres)
      # vacuous when go selects no test file that exists only with the integration tag; a go list failure (for example
      # a malformed build constraint) must fail the guard rather than read as "nothing selected"
      with=$(test_files integration) || die "go list -tags integration failed"
      without=$(test_files none) || die "go list failed"
      tmp=$(mktemp -d) || die "mktemp failed"
      printf '%s\n' "$with" > "$tmp/with" || die "writing the temp file failed"
      printf '%s\n' "$without" > "$tmp/without" || die "writing the temp file failed"
      only=$(LC_ALL=C comm -23 "$tmp/with" "$tmp/without") || die "comm failed"
      rm -rf "$tmp"
      [ -z "$only" ] ;;
    contract-dq-gen)
      set -- "$root"/cmd/dq/*.go
      [ -e "$1" ] || return 0   # no Go file at all
      n=$(awk '!/^[ \t]*(\/\/.*)?$/ && !/^(package main|func main\(\) *\{ *\}|func main\(\) *\{|\})$/ {n++} END {print n + 0}' "$@") || die "awk failed"
      [ "$n" = 0 ] ;;
  esac
}

# GitHub workflow-command data escaping: % first, then CR and LF
esc() { awk 'BEGIN{ORS=""} {gsub(/%/,"%25"); gsub(/\r/,"%0D"); if(NR>1) printf "%%0A"; print}' <<EOF
$1
EOF
}
field() { awk -F'|' -v n="$2" '{f=$n; gsub(/^[ \t]+|[ \t]+$/,"",f); print f}' <<EOF
$1
EOF
}
nfields() { awk -F'|' '{print NF}' <<EOF
$1
EOF
}

row() {
  awk -F'|' -v j="$1" '{g=$1; gsub(/^[ \t]+|[ \t]+$/,"",g)} g==j {print}' <<EOF
$body
EOF
}
rowcount() {
  awk -F'|' -v j="$1" '{g=$1; gsub(/^[ \t]+|[ \t]+$/,"",g)} g==j {c++} END {print c + 0}' <<EOF
$body
EOF
}

for job in integration-postgres contract-dq-gen; do
  nrows=$(rowcount "$job") || die "awk failed"
  [ "$nrows" -le 1 ] 2>/dev/null || die "duplicate or unreadable rows for $job in the allow file"
  r=$(row "$job") || die "awk failed"
  if is_vacuous "$job"; then
    if [ -z "$r" ]; then
      say "::error::$job verifies nothing and has no row in tools/ci/vacuous-jobs.allow" || die "writing an annotation failed"; fail=1; continue
    fi
    nf=$(nfields "$r") || die "awk failed"
    if ! [ "$nf" -eq 4 ] 2>/dev/null; then
      say "::error::$job row must have exactly 4 | separated fields (job | reason | owner | expiry)" || die "writing an annotation failed"; fail=1; continue
    fi
    reason=$(field "$r" 2) || die "awk failed"
    owner=$(field "$r" 3) || die "awk failed"
    exp=$(field "$r" 4) || die "awk failed"
    if [ -z "$reason" ] || [ -z "$owner" ] || ! valid_date "$exp"; then
      say "::error::$job row needs reason, owner and a YYYY-MM-DD expiry" || die "writing an annotation failed"; fail=1; continue
    fi
    exp_n=$(date_num "$exp") || die "date_num failed"
    if ! [ "$today_n" -le "$exp_n" ] 2>/dev/null; then
      say "::error::$job row expired on $exp (owner $owner): implement the check or renew the row in review" || die "writing an annotation failed"; fail=1; continue
    fi
    msg=$(esc "$reason (owner $owner, expires $exp)") || die "awk failed"
    say "::warning title=$job NOT RUN::$msg" || die "writing an annotation failed"
    printf '### %s: NOT RUN\n%s. Owner %s, row expires %s. This is not a pass.\n' "$job" "$reason" "$owner" "$exp" >> "$sum" \
      || die "writing GITHUB_STEP_SUMMARY failed"   # one write, so there is no partially written summary to miss
    echo "$job=not-run" >> "$out" || die "writing GITHUB_OUTPUT failed"
  else
    if [ -n "$r" ]; then
      say "::error::$job can run real checks now but its row in vacuous-jobs.allow still exists: delete the row" || die "writing an annotation failed"; fail=1; continue
    fi
    echo "$job=run" >> "$out" || die "writing GITHUB_OUTPUT failed"
  fi
done
exit $fail
