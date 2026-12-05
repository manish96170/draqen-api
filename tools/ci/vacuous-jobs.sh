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
[ -f "$allow" ] || { echo "::error::allow file $allow missing"; exit 1; }

# Prints a file name when its //go:build line (or all // +build lines, space=OR comma=AND, ! negates) holds with integration (and only then a hit: it must turn the result from false to true), linux, arm64, unix, gc and go1.N true and every other tag false.
TAGEVAL='
function lex(str,   t) { n = 0; pos = 1
  while (pos <= length(str)) { c = substr(str, pos, 1)
    if (c ~ /[ \t]/) { pos++; continue }
    if (substr(str, pos, 2) == "&&" || substr(str, pos, 2) == "||") { tok[++n] = substr(str, pos, 2); pos += 2; continue }
    if (c == "(" || c == ")" || c == "!") { tok[++n] = c; pos++; continue }
    if (match(substr(str, pos), /^[A-Za-z0-9_.]+/)) { tok[++n] = substr(str, pos, RLENGTH); pos += RLENGTH; continue }
    bad = 1; return 0 }
}
function tagtrue(t) { return ((t == "integration" && ival) || t == "linux" || t == "arm64" || t == "unix" || t == "gc" || t ~ /^go1\.[0-9]+$/) }
function p_or(   v, w) { v = p_and(); while (i <= n && tok[i] == "||") { i++; w = p_and(); v = (v || w) } return v }
function p_and(   v, w) { v = p_not(); while (i <= n && tok[i] == "&&") { i++; w = p_not(); v = (v && w) } return v }
function p_not(   v) {
  if (i > n) { bad = 1; return 0 }
  if (tok[i] == "!") { i++; return !p_not() }
  if (tok[i] == "(") { i++; v = p_or(); if (tok[i] == ")") i++; else bad = 1; return v }
  if (tok[i] ~ /^(\)|&&|\|\|)$/) { bad = 1; return 0 }
  return tagtrue(tok[i++])
}
function legacy(line,   k, m, terms, parts, j, any, all, w) { # one // +build line
  m = split(line, terms, /[ \t]+/); any = 0
  for (k = 1; k <= m; k++) { if (terms[k] == "") continue
    split(terms[k], parts, ","); all = 1
    for (j = 1; j in parts; j++) { w = parts[j]; if (substr(w, 1, 1) == "!") all = all && !tagtrue(substr(w, 2)); else all = all && tagtrue(w) }
    delete parts; any = any || all }
  return any }
function evalgo(expr,   v) { bad = 0; i = 1; lex(expr); v = p_or(); return (!bad && i > n && v) }
FNR == 1 { done = 0; seenlegacy = 0; legok = 1; hit = 0 }
done { next }
/^package / { done = 1; if (!hit && seenlegacy && legok) print FILENAME; next }
/^\/\/go:build / { sub(/^\/\/go:build /, ""); e = $0; ival = 1; a = evalgo(e); ival = 0; b = evalgo(e); if (a && !b) print FILENAME; done = 1; next }
/^\/\/ \+build / { sub(/^\/\/ \+build /, ""); seenlegacy = 1; ival = 1; a = legacy($0); ival = 0; b = legacy($0); legok = legok && a && !b }
'

is_vacuous() { # job -> 0 when its precondition is absent
  case $1 in
    integration-postgres)
      # a file counts when its build constraint is satisfiable with integration=true on the CI platform (linux/arm64) and every other tag false; negations
      # (!integration, !(integration), ! integration), testdata and vendor trees never count
      hits=$(find "$root" \( -name testdata -o -name vendor \) -prune -o -type f -name '*_test.go' -exec awk "$TAGEVAL" {} +) \
        || { echo "::error::build-tag evaluation failed" >&2; exit 1; }
      [ -z "$hits" ] ;;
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
    echo "### $job: NOT RUN" >> "$sum"
    echo "$reason. Owner $owner, row expires $exp. This is not a pass." >> "$sum"
    echo "$job=not-run" >> "$out"
  else
    if [ -n "$r" ]; then
      echo "::error::$job can run real checks now but its row in vacuous-jobs.allow still exists: delete the row"; fail=1; continue
    fi
    echo "$job=run" >> "$out"
  fi
done
exit $fail
