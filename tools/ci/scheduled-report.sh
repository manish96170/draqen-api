#!/usr/bin/env bash
# Report-only gate of the scheduled FULL pipeline (ci.yml and platform-checks.yml run on schedule). Looks at the newest
# finished scheduled run of each workflow on main: if one is red it opens or updates ONE issue titled "Scheduled full
# pipeline failing" (label scheduled-full) with the failing jobs, the run URL and the commits since the last green
# scheduled run; if all are green it comments on that issue and closes it. It never fails a merge and needs only
# issues: write, contents: read, actions: read.
# Env: GITHUB_REPOSITORY, GH_TOKEN; DRY_RUN=1 prints what it would do and changes nothing.
set -euo pipefail

repo="${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}"
dry="${DRY_RUN:-0}"
branch="${REPORT_BRANCH:-main}"
title="Scheduled full pipeline failing"
label="scheduled-full"
workflows=(ci.yml platform-checks.yml)
max_commits=60

say() { printf '%s\n' "$*"; }

finished_runs() { # newest first: scheduled runs on the branch that ended success or red (cancelled and skipped are ignored)
  gh api "repos/$repo/actions/workflows/$1/runs?event=schedule&branch=$branch&status=completed&per_page=30" \
    --jq '[.workflow_runs[] | select(.conclusion=="success" or .conclusion=="failure" or .conclusion=="timed_out") | {id, html_url, head_sha, conclusion}]'
}

failing_jobs() {
  gh api --paginate "repos/$repo/actions/runs/$1/jobs?per_page=100" \
    --jq '.jobs[] | select(.conclusion=="failure" or .conclusion=="timed_out") | "- [\(.name)](\(.html_url))"'
}

commits_since_green() { # $1 = runs json, $2 = red run id, $3 = red head sha
  local green
  green=$(jq -r --arg id "$2" '(map(.id|tostring)|index($id)) as $i | .[$i+1:] | map(select(.conclusion=="success")) | .[0].head_sha // empty' <<<"$1")
  if [ -z "$green" ]; then say "No earlier green scheduled run is on record, so the suspects cannot be narrowed down."; return; fi
  if [ "$green" = "$3" ]; then say "The last green scheduled run was on the same commit (\`${green:0:7}\`): the failure is flaky or environmental."; return; fi
  say "Commits since the last green scheduled run (\`${green:0:7}\`):"; say ""
  # shellcheck disable=SC2016  # the jq program is single quoted on purpose
  if ! gh api "repos/$repo/compare/$green...$3" | jq -r --argjson max "$max_commits" \
    '.total_commits as $n | (.commits | reverse | .[:$max][] | "- `\(.sha[0:7])` \(.commit.message | split("\n")[0]) (\(.author.login // "unknown"))"), (if $n > $max then "- ... and \($n - $max) more" else empty end)'; then
    say "- (the comparison with \`${green:0:7}\` failed: use git log ${green:0:7}..${3:0:7})"
  fi
}

red_sections="" ; marker="" ; all_ok=true ; seen=0
for wf in "${workflows[@]}"; do
  runs=$(finished_runs "$wf")
  [ "$(jq length <<<"$runs")" -gt 0 ] || { say "$wf: no finished scheduled run yet"; continue; }
  seen=$((seen + 1))
  id=$(jq -r '.[0].id' <<<"$runs"); url=$(jq -r '.[0].html_url' <<<"$runs"); sha=$(jq -r '.[0].head_sha' <<<"$runs")
  state=$(jq -r '.[0].conclusion' <<<"$runs")
  say "$wf: newest scheduled run $id is $state"
  [ "$state" = success ] && continue
  all_ok=false
  marker="$marker$id,"
  red_sections+="### $wf"$'\n\n'"Run: $url"$'\n\n'"Failing jobs:"$'\n\n'"$(failing_jobs "$id")"$'\n\n'"$(commits_since_green "$runs" "$id" "$sha")"$'\n\n'
done

open_issue=$(gh api "repos/$repo/issues?state=open&per_page=100" --jq '[.[] | select(.pull_request|not) | select(.title=="'"$title"'")] | .[0].number // empty')

if [ "$all_ok" = true ]; then
  [ "$seen" -gt 0 ] || { say "no scheduled run has finished yet: nothing to report"; exit 0; }
  [ -n "$open_issue" ] || { say "green, no open issue"; exit 0; }
  say "green again: closing #$open_issue"
  [ "$dry" = 1 ] || gh issue close "$open_issue" -R "$repo" --comment "The scheduled full pipeline is green again (newest scheduled run of every workflow passed). Closing."
  exit 0
fi

body="The scheduled full pipeline (every test, all dbtest shards, integration and security, no selection) is red on \`$branch\`. It is report-only: it does not block merges, but a red scheduled run is everyone's problem. The commit list names the suspects. If one of them is yours, look first." 
body+=$'\n\n'"$red_sections"$'\n'"<!-- runs:$marker -->"

if [ "$dry" = 1 ]; then
  say "DRY RUN: would $([ -n "$open_issue" ] && echo "update #$open_issue" || echo create) the issue '$title' with label $label:"; say ""; say "$body"; exit 0
fi

if ! gh label list -R "$repo" --limit 200 --json name --jq '.[].name' | grep -qx "$label"; then
  gh label create "$label" -R "$repo" --color B60205 --description "The scheduled full pipeline is failing" || true
fi
file=$(mktemp); printf '%s\n' "$body" > "$file"
if [ -z "$open_issue" ]; then
  gh issue create -R "$repo" --title "$title" --body-file "$file" --label "$label" || gh issue create -R "$repo" --title "$title" --body-file "$file"
else
  if gh api "repos/$repo/issues/$open_issue" --jq .body | grep -qF "<!-- runs:$marker -->"; then
    say "#$open_issue already describes these runs"; rm -f "$file"; exit 0
  fi
  gh issue edit "$open_issue" -R "$repo" --body-file "$file"
  gh issue comment "$open_issue" -R "$repo" --body "Still failing in a newer scheduled run. The description is updated (failing jobs, run URL, commits)."
fi
rm -f "$file"
