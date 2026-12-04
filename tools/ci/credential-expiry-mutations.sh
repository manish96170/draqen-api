#!/usr/bin/env bash
# Mutation check for F00-U83. Mutants are applied through a go build overlay with the mutated file in a temp dir; the source tree is never
# written. Results are read from `go test -json`: the baseline must be green and show every expected test passing, and a mutant is killed
# only when the go command exits 1 with no panic, fatal error, timeout or build/setup failure and at least one of the tests named for that
# mutant failed. Anything else is an error. GO_BIN overrides the go command (used by the self-test).
set -u
cd "$(dirname "$0")/../.."
GO_BIN=${GO_BIN:-go}
pkgs="./internal/platform/reqctx ./internal/platform/authz"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/dq-u83-mut.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
child=
trap '[ -n "$child" ] && kill "$child" 2>/dev/null; exit 130' INT TERM
fail=0
# runtests runs go in the background and waits, so an interrupt is handled at once instead of after the test run.
# Output lands in $out and the exit code in $rc (no command substitution, which would delay the trap).
runtests() { "$GO_BIN" test -count=1 -json "$@" $pkgs >"$tmp/out" 2>&1 & child=$!; wait $child; rc=$?; child=; out=$(<"$tmp/out"); }
# passed|failed TEST...: tests that passed or failed (top-level or subtest) in the json stream on stdin.
events() { jq -Rrs --arg a "$1" '[split("\n")[] | fromjson? | select(.Action==$a and .Test!=null) | .Test | split("/")[0]] | unique[]'; }
# bad: output lines that are a runtime or tool failure rather than a test assertion: a panic or fatal error not attributed to a test
# (a panic inside a test is that test failing and is judged by the expected-test rule), a timeout, a build or setup failure.
bad() { jq -Rrs '[split("\n")[] | fromjson? | select(.Output!=null) | select((.Test==null and (.Output|test("^(panic:|fatal error)"))) or (.Output|test("test timed out|\\[(build|setup) failed\\]|build failed")))] | length'; }
runtests
baseline=$out
if [ $rc -ne 0 ] || [ "$(bad <<<"$baseline")" != 0 ]; then echo "ERROR baseline run is not green"; echo "$baseline" | tail -20; exit 2; fi
passed=$(events pass <<<"$baseline")
mutate() { # file, sed expression, label, expected tests (space separated)
	local src="$PWD/$1" want t
	for t in $4; do grep -qx "$t" <<<"$passed" || { echo "ERROR    $3 (baseline did not run $t)"; fail=2; return; }; done
	sed -E "$2" "$src" >"$tmp/m.go"
	if cmp -s "$src" "$tmp/m.go"; then echo "NOOP     $3"; fail=1; return; fi
	printf '{"Replace":{"%s":"%s"}}' "$src" "$tmp/m.go" >"$tmp/overlay.json"
	local failed hit=0
	runtests -overlay "$tmp/overlay.json"
	failed=$(events fail <<<"$out")
	for t in $4; do grep -qx "$t" <<<"$failed" && hit=1; done
	if [ $rc -eq 0 ]; then echo "SURVIVED $3"; fail=1
	elif [ $rc -ne 1 ] || [ "$(bad <<<"$out")" != 0 ]; then echo "ERROR    $3 (tool, build or runtime failure, exit $rc)"; echo "$out" | tail -10; fail=2
	elif [ $hit -eq 0 ]; then echo "ERROR    $3 (failed, but not in the expected tests: $4)"; fail=2
	else echo "killed   $3"; fi
}
C=internal/platform/authz/credential_expiry.go
mutate internal/platform/reqctx/credential.go 's/!now.Before\(c.ExpiresAt\)/now.After(c.ExpiresAt)/' "boundary instant counts as valid" TestCredentialExpiredAtBoundary
mutate internal/platform/reqctx/credential.go 's/!c.ExpiresAt.IsZero\(\) && //' "zero value expires" TestCredentialZeroValueHasNoExpiry
mutate $C 's/c.Before\(first\)/c.After(first)/' "latest instead of earliest" TestPlanUntilIsEarliestOfBounds
mutate $C 's/first = c$/first = first/' "credential bound ignored" TestPlanUntilIsEarliestOfBounds
mutate $C 's/\|\| !r.credExpired\(\)/|| true/' "expired credential resolves instead of stopping" TestExpiredCredentialLoadsNothing
mutate $C 's/err != nil \|\| //' "expiry hides transaction and realm errors" TestExpiredCredentialKeepsTransactionAndRealmErrors
mutate $C 's/d.Allow && r.credExpired\(\)/false/' "no recheck before an allow" TestCredentialExpiringDuringResolutionIsRefused
mutate $C 's/if c.ExpiresAt.IsZero\(\) \{/if true {/' "expiry not in the plan key" TestShortCredentialDoesNotShapeLongCredentialEntry
mutate $C 's/FormatInt\(c.ExpiresAt.Unix\(\), 10\) \+ "\." \+ strconv.Itoa\(c.ExpiresAt.Nanosecond\(\)\)/FormatInt(c.ExpiresAt.UnixNano(), 10)/' "key overflows" TestFarFutureExpiriesDoNotShareAnEntry
mutate internal/platform/authz/plan.go 's/err == nil && r.credExpired\(\)/false/' "plan miss stores or returns an expired plan" TestCredentialExpiringDuringResolutionIsRefused
mutate internal/platform/authz/plan.go 's/if r.credExpired\(\) \{/if false {/' "no fresh expiry check on cache hit" TestCredentialExpiringDuringCacheHitIsRefused
# Equivalent mutant, deliberately not run: with the expiry in the plan key and the checks above, the entry bound planUntil gives putUntil is
# defence in depth with no observable effect; planUntil itself is covered by TestPlanUntilIsEarliestOfBounds.
exit $fail
