#!/usr/bin/env bash
# Mutation check for F00-U83. Mutants are applied through a go build overlay with the mutated file in a temp dir; the source tree is never
# written. Only the tests named for a mutant are run (-run), so a run takes seconds per mutant. Results are read from `go test -json`:
# the baseline must be green with every named test passing; a mutant is killed only when the go command exits 1, every output line is
# structured JSON, there is no panic, fatal error, timeout, build or setup failure (attributed to a test or not), and the failing tests
# are all among the named ones and include at least one. Anything else is an error. GO_BIN overrides the go command (used by the
# self-test).
set -u
cd "$(dirname "$0")/../.."
GO_BIN=${GO_BIN:-go}
pkgs="./internal/platform/reqctx ./internal/platform/authz"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/dq-u83-mut.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
child=
trap '[ -n "$child" ] && kill "$child" 2>/dev/null; exit 130' INT TERM
fail=0
# runtests TESTS [go args]: output lands in $out and the exit code in $rc (no command substitution, which would delay the trap).
runtests() {
	local re="^($(tr ' ' '|' <<<"$1"))\$"; shift
	"$GO_BIN" test -count=1 -json -vet=off -run "$re" "$@" $pkgs >"$tmp/out" 2>&1 & child=$!; wait $child; rc=$?; child=; out=$(<"$tmp/out")
}
# events ACTION: top-level test names with that action in the json stream on stdin.
events() { jq -Rrs --arg a "$1" '[split("\n")[] | fromjson? | select(.Action==$a and .Test!=null) | .Test | split("/")[0]] | unique[]'; }
# bad: runtime or tool failures: any panic or fatal error, a timeout, a build or setup failure, or a line that is not json.
bad() { jq -Rrs '[split("\n")[] | select(length>0) | (try fromjson catch {Output:"NOT-JSON"}) | select((.Output // "") | test("^(panic:|fatal error)|test timed out|\\[(build|setup) failed\\]|build failed|^NOT-JSON$"))] | length'; }
ALL="TestCredentialExpiredAtBoundary TestCredentialZeroValueHasNoExpiry TestPlanUntilIsEarliestOfBounds TestExpiredCredentialLoadsNothing \
TestExpiredCredentialKeepsTransactionAndRealmErrors TestCredentialExpiringDuringResolutionIsRefused TestShortCredentialDoesNotShapeLongCredentialEntry \
TestFarFutureExpiriesDoNotShareAnEntry TestCredentialExpiringDuringCacheHitIsRefused TestCredentialExpiringWhileInsertionBlocksIsRefused \
TestInstanceAtomOutsideTransactionKeepsTheGuard"
runtests "$ALL"
if [ $rc -ne 0 ] || [ "$(bad <<<"$out")" != 0 ]; then echo "ERROR baseline run is not green"; echo "$out" | tail -20; exit 2; fi
passed=$(events pass <<<"$out")
for t in $ALL; do grep -qx "$t" <<<"$passed" || { echo "ERROR baseline did not run $t"; exit 2; }; done
mutate() { # file, sed expression, label, expected tests (space separated)
	local src="$PWD/$1" t f hit=0 stray=0
	sed -E "$2" "$src" >"$tmp/m.go"
	if cmp -s "$src" "$tmp/m.go"; then echo "NOOP     $3"; fail=1; return; fi
	printf '{"Replace":{"%s":"%s"}}' "$src" "$tmp/m.go" >"$tmp/overlay.json"
	runtests "$4" -overlay "$tmp/overlay.json"
	for f in $(events fail <<<"$out"); do
		case " $4 " in *" $f "*) hit=1 ;; *) stray=1 ;; esac
	done
	if [ $rc -eq 0 ]; then echo "SURVIVED $3"; fail=1
	elif [ $rc -ne 1 ] || [ "$(bad <<<"$out")" != 0 ]; then echo "ERROR    $3 (tool, build or runtime failure, exit $rc)"; echo "$out" | tail -10; fail=2
	elif [ $stray -eq 1 ] || [ $hit -eq 0 ]; then echo "ERROR    $3 (failing tests are not the expected ones: $4)"; fail=2
	else echo "killed   $3"; fi
}
C=internal/platform/authz/credential_expiry.go
P=internal/platform/authz/plan.go
mutate internal/platform/reqctx/credential.go 's/!now.Before\(c.ExpiresAt\)/now.After(c.ExpiresAt)/' "boundary instant counts as valid" TestCredentialExpiredAtBoundary
mutate internal/platform/reqctx/credential.go 's/!c.ExpiresAt.IsZero\(\) && //' "zero value expires" TestCredentialZeroValueHasNoExpiry
mutate $C 's/c.Before\(first\)/c.After(first)/' "latest instead of earliest" TestPlanUntilIsEarliestOfBounds
mutate $C 's/first = c$/first = first/' "credential bound ignored" TestPlanUntilIsEarliestOfBounds
mutate $C 's/\|\| !r.credExpired\(\)/|| true/' "expired credential resolves instead of stopping" TestExpiredCredentialLoadsNothing
mutate $C 's/err != nil \|\| //' "expiry hides workspace errors" TestExpiredCredentialKeepsTransactionAndRealmErrors
mutate $C 's/r.txGuard\(\)/error(nil)/' "no transaction guard before expiry" TestInstanceAtomOutsideTransactionKeepsTheGuard
mutate $C 's/d.Allow && r.credExpired\(\)/false/' "no recheck before an allow" TestCredentialExpiringDuringResolutionIsRefused
mutate $C 's/if c.ExpiresAt.IsZero\(\) \{/if true {/' "expiry not in the plan key" TestShortCredentialDoesNotShapeLongCredentialEntry
mutate $C 's/FormatInt\(c.ExpiresAt.Unix\(\), 10\) \+ "\." \+ strconv.Itoa\(c.ExpiresAt.Nanosecond\(\)\)/FormatInt(c.ExpiresAt.UnixNano(), 10)/' "key overflows" TestFarFutureExpiriesDoNotShareAnEntry
mutate $P 's/^\tif r.credExpired\(\) \{/\tif false {/' "no expiry check after the plan insertion" TestCredentialExpiringWhileInsertionBlocksIsRefused
mutate $P 's/^\t\t\tif r.credExpired\(\) \{/\t\t\tif false {/' "no fresh expiry check on cache hit" TestCredentialExpiringDuringCacheHitIsRefused
# Equivalent mutant, deliberately not run: dropping the pre-store check in planFor changes nothing observable, since the stored entry
# expires at the credential expiry and every hit rechecks; likewise the entry bound planUntil gives putUntil. Both are defence in depth.
exit $fail
