#!/usr/bin/env bash
# Self-test of credential-expiry-mutations.sh. A broken or misleading test runner must never produce a "killed" line or exit 0, and an
# interrupted run must remove its own temp dir and leave the source tree untouched. The interruption check itself is proven able to fail
# with stub scripts that never start, ignore the signal, or exit at once.
set -u
cd "$(dirname "$0")/../.."
MUT=tools/ci/credential-expiry-mutations.sh
d=$(mktemp -d "${TMPDIR:-/tmp}/dq-u83-self.XXXXXX"); trap 'rm -rf "$d"' EXIT
ok=0; bad() { echo "FAIL $*"; ok=1; }
tests=$(grep -h '^func Test' internal/platform/authz/credential_expiry*_test.go internal/platform/reqctx/credential_test.go | sed 's/^func \(Test[A-Za-z0-9_]*\).*/\1/')
passjson() { for t in $tests; do printf '{"Action":"pass","Test":"%s"}\n' "$t"; done; }
mkfake() { # name, body run for the mutant stage ($1 is -count... so detect -overlay)
	{ echo '#!/bin/bash'; echo 'for a in "$@"; do [ "$a" = -overlay ] && mutant=1; done'
	  echo "if [ -z \"\${mutant:-}\" ]; then cat <<'J'"; passjson; echo "J"; echo "exit 0; fi"; echo "$2"; } >"$d/$1"; chmod +x "$d/$1"
}
mkfake alwaysfail 'exit 42'
printf '#!/bin/sh\nexit 42\n' >"$d/alwaysfail"
mkfake mixed 'echo "--- FAIL: TestUnrelated"; echo "fatal error: runner crashed"; exit 42'
mkfake unrelated 'echo "{\"Action\":\"fail\",\"Test\":\"TestUnrelated\"}"; exit 1'
mkfake panics 'echo "{\"Action\":\"fail\",\"Test\":\"TestCredentialExpiredAtBoundary\"}"; echo "{\"Action\":\"output\",\"Output\":\"panic: boom\\n\"}"; exit 1'
F='{"Action":"fail","Test":"TestCredentialExpiredAtBoundary"}'
mkfake attributed "echo '{\"Action\":\"output\",\"Test\":\"TestCredentialExpiredAtBoundary\",\"Output\":\"panic: boom\\n\"}'; echo '$F'; exit 1"
mkfake twofails "echo '$F'; echo '{\"Action\":\"fail\",\"Test\":\"TestUnrelated\"}'; exit 1"
mkfake noise "echo '$F'; echo 'something unstructured'; exit 1"
for f in alwaysfail mixed unrelated panics attributed twofails noise; do
	out=$(GO_BIN="$d/$f" $MUT 2>&1); rc=$?
	{ [ $rc -ne 0 ] && ! grep -q '^killed' <<<"$out"; } || bad "runner '$f' produced a kill report or exit 0"
done

# check_interrupt SCRIPT [stubdir-env]: start SCRIPT with a runner that signals readiness once it is at the mutant stage; require the
# ready signal, the owned temp dir with its overlay, then TERM must end it (non-zero) with that dir removed and the tree unchanged.
check_interrupt() {
	local script=$1 base ready decoy pid before own n
	base=$(mktemp -d "$d/base.XXXXXX"); ready="$base/ready"
	decoy="$base/dq-u83-mut.decoy"; mkdir "$decoy" # another run's dir must neither be touched nor confuse the check
	mkfake slow "echo started >\"$ready\"; sleep 60"
	before=$(git status --porcelain)
	TMPDIR=$base GO_BIN="$d/slow" "$script" >/dev/null 2>&1 & pid=$!
	for _ in $(seq 1 600); do [ -e "$ready" ] && break; kill -0 $pid 2>/dev/null || break; sleep 0.1; done
	[ -e "$ready" ] || { kill -9 $pid 2>/dev/null; return 1; }
	own=$(ls -d "$base"/dq-u83-mut.* | grep -v decoy)
	[ "$(wc -l <<<"$own")" -eq 1 ] && [ -e "$own/overlay.json" ] || { kill -9 $pid 2>/dev/null; return 1; }
	kill -TERM $pid 2>/dev/null
	for _ in $(seq 1 50); do kill -0 $pid 2>/dev/null || break; sleep 0.1; done
	if kill -0 $pid 2>/dev/null; then kill -9 $pid 2>/dev/null; pkill -P $pid 2>/dev/null; return 1; fi
	wait $pid; n=$?
	[ $n -ne 0 ] && [ ! -e "$own" ] && [ -d "$decoy" ] && [ "$(git status --porcelain)" = "$before" ]
}
check_interrupt "$MUT" || bad "the real script does not survive an interrupt cleanly"
printf '#!/bin/sh\nexit 0\n' >"$d/nostart"; chmod +x "$d/nostart"
printf '#!/bin/bash\ntrap "" TERM\nmkdir -p "$TMPDIR/dq-u83-mut.own"; echo {} >"$TMPDIR/dq-u83-mut.own/overlay.json"\n"$GO_BIN" -overlay x\n' >"$d/ignores"; chmod +x "$d/ignores"
check_interrupt "$d/nostart" && bad "interrupt check passes a script that never starts"
check_interrupt "$d/ignores" && bad "interrupt check passes a script that ignores the signal"
[ $ok -eq 0 ] && echo "selftest ok"
exit $ok
