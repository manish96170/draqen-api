#!/usr/bin/env bash
# Mutation check for F00-U83. Mutants are applied through a go build overlay with the mutated file in a temp dir, so the source tree is never
# written. A mutant counts as killed only when a test assertion fails ("--- FAIL"); build, setup and tool errors fail the run, and a clean
# baseline is required first. GO_BIN overrides the go command (used by the self-test).
set -u
cd "$(dirname "$0")/../.."
GO_BIN=${GO_BIN:-go}
pkgs="./internal/platform/reqctx ./internal/platform/authz"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/dq-u83-mut.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM
fail=0
runtests() { "$GO_BIN" test -count=1 "$@" $pkgs 2>&1; }
if ! base=$(runtests); then
	echo "ERROR baseline run is not green; no mutant can be judged"; echo "$base" | tail -20; exit 2
fi
mutate() { # file, sed expression, label
	local src; src="$PWD/$1"
	sed -E "$2" "$src" >"$tmp/m.go"
	if cmp -s "$src" "$tmp/m.go"; then echo "NOOP     $3"; fail=1; return; fi
	printf '{"Replace":{"%s":"%s"}}' "$src" "$tmp/m.go" >"$tmp/overlay.json"
	local out rc=0
	out=$(runtests -overlay "$tmp/overlay.json") || rc=$?
	if [ $rc -eq 0 ]; then echo "SURVIVED $3"; fail=1
	elif grep -qE '\[(build|setup) failed\]' <<<"$out" || ! grep -q '^--- FAIL' <<<"$out"; then
		echo "ERROR    $3 (not an assertion failure)"; echo "$out" | tail -10; fail=2
	else echo "killed   $3"; fi
}
mutate internal/platform/reqctx/credential.go 's/!now.Before\(c.ExpiresAt\)/now.After(c.ExpiresAt)/' "boundary instant counts as valid"
mutate internal/platform/reqctx/credential.go 's/!c.ExpiresAt.IsZero\(\) && //' "zero value expires"
mutate internal/platform/authz/credential_expiry.go 's/c.Before\(first\)/c.After(first)/' "latest instead of earliest"
mutate internal/platform/authz/credential_expiry.go 's/first = c$/first = first/' "credential bound ignored"
mutate internal/platform/authz/credential_expiry.go 's/if r.actor.Credential.ExpiredAt\(r.e.d.Clock.Now\(\)\) \{/if false {/' "privileged and Can paths ignore expiry"
mutate internal/platform/authz/credential_expiry.go 's/if c.ExpiresAt.IsZero\(\) \{/if true {/' "expiry not in the plan key"
# Equivalent mutant, deliberately not run: with the expiry in the plan key and the fresh check on every hit, the entry bound planUntil
# gives putUntil is defence in depth and has no observable effect; planUntil itself is covered by TestPlanUntilIsEarliestOfBounds.
#mutate internal/platform/authz/plan.go 's/r.planUntil\(\)\)/r.firstExpiry())/' "cache ignores credential expiry"
mutate internal/platform/authz/plan.go 's/if r.actor.Credential.ExpiredAt\(r.e.d.Clock.Now\(\)\) \{/if false {/' "no fresh expiry check on cache hit"
exit $fail
