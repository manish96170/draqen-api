#!/usr/bin/env bash
# Self-test of scheduled-report.sh with a fake gh: red opens an issue with the suspects, red again with the same runs
# changes nothing, green closes the issue.
# shellcheck disable=SC2016  # the expected texts hold literal backticks
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
mkdir "$work/bin"
cat > "$work/bin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "gh $*" >> "$LOG"
case "$1" in
  issue|label) [ "$1 $2" = "label list" ] && echo "other"; exit 0 ;;
esac
url=""; jqexpr=""
for ((i = 1; i <= $#; i++)); do
  a="${!i}"
  case "$a" in repos/*) url="$a" ;; --jq) j=$((i + 1)); jqexpr="${!j}" ;; esac
done
case "$url" in
  *workflows/ci.yml/runs*) out="{\"workflow_runs\":[{\"id\":$CI_NEW,\"html_url\":\"https://x/$CI_NEW\",\"head_sha\":\"ccccccc1\",\"conclusion\":\"$CI_NEW_STATE\"},{\"id\":2,\"html_url\":\"https://x/2\",\"head_sha\":\"bbbbbbb1\",\"conclusion\":\"success\"}]}" ;;
  *workflows/platform-checks.yml/runs*) out='{"workflow_runs":[{"id":9,"html_url":"https://x/9","head_sha":"ddddddd1","conclusion":"success"}]}' ;;
  *runs/*/jobs*) out='{"jobs":[{"name":"unit","conclusion":"failure","html_url":"https://x/job"},{"name":"lint","conclusion":"success","html_url":"https://x/ok"}]}' ;;
  *compare/*) out='{"total_commits":2,"commits":[{"sha":"1111111aaa","commit":{"message":"feat: one\nbody"},"author":{"login":"alice"}},{"sha":"2222222bbb","commit":{"message":"fix: two"},"author":null}]}' ;;
  *issues/7) out="{\"body\":\"<!-- runs:3, -->\"}" ;;
  *"/issues?"*) if [ "${OPEN:-0}" = 1 ]; then out='[{"number":7,"title":"Scheduled full pipeline failing"},{"number":8,"title":"other","pull_request":{}}]'; else out='[]'; fi ;;
  *) echo "fake gh: unexpected $*" >&2; exit 1 ;;
esac
if [ -n "$jqexpr" ]; then printf '%s' "$out" | jq -r "$jqexpr"; else printf '%s' "$out"; fi
FAKE
chmod +x "$work/bin/gh"

run() { LOG="$work/log" GITHUB_REPOSITORY=o/r PATH="$work/bin:$PATH" "$here/scheduled-report.sh" 2>&1; }
check() { grep -qF -- "$2" <<<"$1" || { echo "FAIL: missing '$2' in:"; echo "$1"; exit 1; }; }
absent() { ! grep -qF -- "$2" <<<"$1" || { echo "FAIL: unexpected '$2'"; exit 1; }; }
export CI_NEW=3 CI_NEW_STATE=failure
: > "$work/log"

OPEN=0 run > /dev/null
check "$(cat "$work/log")" "gh label create scheduled-full"
check "$(cat "$work/log")" "gh issue create"
out=$(OPEN=0 DRY_RUN=1 run)
check "$out" "[unit](https://x/job)"
check "$out" 'Commits since the last green scheduled run (`bbbbbbb`)'
check "$out" '- `2222222` fix: two (unknown)'
check "$out" '- `1111111` feat: one (alice)'
absent "$out" "lint]"

: > "$work/log"; out=$(OPEN=1 run)
check "$out" "already describes these runs"
absent "$(cat "$work/log")" "issue edit"

: > "$work/log"; CI_NEW=4 out=$(OPEN=1 run) || true
check "$(cat "$work/log")" "gh issue edit 7"
check "$(cat "$work/log")" "gh issue comment 7"

: > "$work/log"; out=$(CI_NEW_STATE=success OPEN=1 run)
check "$out" "closing #7"
check "$(cat "$work/log")" "gh issue close 7"
out=$(CI_NEW_STATE=success OPEN=0 run)
check "$out" "green, no open issue"
echo "scheduled-report selftest ok"
