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
today=${VACUOUS_TODAY:-$(date -u +%Y-%m-%d)}
out=${GITHUB_OUTPUT:-/dev/null}
sum=${GITHUB_STEP_SUMMARY:-/dev/null}
fail=0
tmp=
trap '[ -z "$tmp" ] || rm -rf "$tmp"' EXIT
[ -f "$allow" ] || { echo "::error::allow file $allow missing"; exit 1; }

# *_test.go files go selects: prints one absolute path per line. The flags mirror the integration-postgres job
# (go test -race -tags=integration ./...); go itself decides build constraints, filename suffixes, testdata and vendor.
test_files() { # tags-flag-value (may be empty); status is go list's, not sort's
  out=$(cd "$root" && CGO_ENABLED=1 go list -race ${1:+-tags "$1"} \
    -f '{{$d := .Dir}}{{range .TestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .XTestGoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}' ./...) || return 1
  printf '%s\n' "$out" | LC_ALL=C sort
}

die() { echo "::error::$1" >&2; exit 1; }

is_vacuous() { # job -> 0 when its precondition is absent
  case $1 in
    integration-postgres)
      # vacuous when go selects no test file that exists only with the integration tag; a go list failure (for example
      # a malformed build constraint) must fail the guard rather than read as "nothing selected"
      with=$(test_files integration) || die "go list -tags integration failed"
      without=$(test_files "") || die "go list failed"
      tmp=$(mktemp -d) || die "mktemp failed"
      printf '%s\n' "$with" > "$tmp/with" || die "writing the temp file failed"
      printf '%s\n' "$without" > "$tmp/without" || die "writing the temp file failed"
      only=$(LC_ALL=C comm -23 "$tmp/with" "$tmp/without") || die "comm failed"
      rm -rf "$tmp"
      [ -z "$only" ] ;;
    contract-dq-gen)
      ! ls "$root"/cmd/dq/*.go >/dev/null 2>&1 || ! grep -hvE '^[[:space:]]*(//.*)?$' "$root"/cmd/dq/*.go | grep -vE '^(package main|func main\(\) *\{ *\}|func main\(\) *\{|\})$' | grep -q . ;;
  esac
}

# GitHub workflow-command data escaping: % first, then CR and LF
esc() { printf '%s' "$1" | awk 'BEGIN{ORS=""} {gsub(/%/,"%25"); gsub(/\r/,"%0D"); if(NR>1) printf "%%0A"; print}'; }

row() { grep -v '^[[:space:]]*#' "$allow" | awk -F'|' -v j="$1" '{g=$1; gsub(/^[ \t]+|[ \t]+$/,"",g)} g==j {print; exit}'; }

for job in integration-postgres contract-dq-gen; do
  r=$(row "$job")
  if is_vacuous "$job"; then
    if [ -z "$r" ]; then
      echo "::error::$job verifies nothing and has no row in tools/ci/vacuous-jobs.allow"; fail=1; continue
    fi
    if [ "$(echo "$r" | awk -F'|' '{print NF}')" -ne 4 ]; then
      echo "::error::$job row must have exactly 4 | separated fields (job | reason | owner | expiry)"; fail=1; continue
    fi
    reason=$(echo "$r" | awk -F'|' '{print $2}' | sed 's/^ *//;s/ *$//')
    owner=$(echo "$r" | awk -F'|' '{print $3}' | sed 's/^ *//;s/ *$//')
    exp=$(echo "$r" | awk -F'|' '{print $4}' | sed 's/^ *//;s/ *$//')
    if [ -z "$reason" ] || [ -z "$owner" ] || ! echo "$exp" | grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'; then
      echo "::error::$job row needs reason, owner and a YYYY-MM-DD expiry"; fail=1; continue
    fi
    if [ "$(echo "$today" | tr -d -)" -gt "$(echo "$exp" | tr -d -)" ]; then
      echo "::error::$job row expired on $exp (owner $owner): implement the check or renew the row in review"; fail=1; continue
    fi
    echo "::warning title=$job NOT RUN::$(esc "$reason (owner $owner, expires $exp)")"
    echo "### $job: NOT RUN" >> "$sum" || die "writing GITHUB_STEP_SUMMARY failed"
    echo "$reason. Owner $owner, row expires $exp. This is not a pass." >> "$sum" || die "writing GITHUB_STEP_SUMMARY failed"
    echo "$job=not-run" >> "$out" || die "writing GITHUB_OUTPUT failed"
  else
    if [ -n "$r" ]; then
      echo "::error::$job can run real checks now but its row in vacuous-jobs.allow still exists: delete the row"; fail=1; continue
    fi
    echo "$job=run" >> "$out" || die "writing GITHUB_OUTPUT failed"
  fi
done
exit $fail
