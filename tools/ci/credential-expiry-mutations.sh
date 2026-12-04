#!/usr/bin/env bash
# Mutation check for F00-U83: every mutant of the credential expiry code must make a test fail.
set -u
cd "$(dirname "$0")/../.."
pkgs="./internal/platform/reqctx ./internal/platform/authz"
fail=0
mutate() { # file, sed expression, label
	cp "$1" "$1.orig"
	sed -i.bak -E "$2" "$1" && rm -f "$1.bak"
	if cmp -s "$1" "$1.orig"; then echo "NOOP   $3"; fail=1
	elif go test -count=1 $pkgs >/dev/null 2>&1; then echo "SURVIVED $3"; fail=1
	else echo "killed $3"; fi
	mv "$1.orig" "$1"
}
mutate internal/platform/reqctx/credential.go 's/!now.Before\(c.ExpiresAt\)/now.After(c.ExpiresAt)/' "boundary instant counts as valid"
mutate internal/platform/reqctx/credential.go 's/!c.ExpiresAt.IsZero\(\) && //' "zero value expires"
mutate internal/platform/authz/credential_expiry.go 's/c.Before\(first\)/c.After(first)/' "latest instead of earliest"
mutate internal/platform/authz/credential_expiry.go 's/first = c$/first = first/' "credential bound ignored"
mutate internal/platform/authz/plan.go 's/r.planUntil\(\)\)/r.firstExpiry())/' "cache ignores credential expiry"
mutate internal/platform/authz/plan.go 's/if r.actor.Credential.ExpiredAt\(now\) \{/if false {/' "no check on cache hit"
mutate internal/platform/authz/credential.go 's/if r.actor.Credential.ExpiredAt\(r.e.d.Clock.Now\(\)\) \{/if false {/' "Can ignores expiry"
exit $fail
