#!/usr/bin/env bash
# Self-test of credential-expiry-mutations.sh: a broken test runner must not produce a successful kill report, and an interrupted run
# must leave the source tree untouched.
set -u
cd "$(dirname "$0")/../.."
d=$(mktemp -d "${TMPDIR:-/tmp}/dq-u83-self.XXXXXX"); trap 'rm -rf "$d"' EXIT
printf '#!/bin/sh\nexit 42\n' >"$d/fakego"; chmod +x "$d/fakego"
out=$(GO_BIN="$d/fakego" tools/ci/credential-expiry-mutations.sh 2>&1); rc=$?
if [ $rc -eq 0 ] || grep -q '^killed' <<<"$out"; then echo "FAIL broken runner reported success"; exit 1; fi
before=$(git status --porcelain)
printf '#!/bin/sh\nsleep 30\n' >"$d/slowgo"; chmod +x "$d/slowgo"
GO_BIN="$d/slowgo" tools/ci/credential-expiry-mutations.sh >/dev/null 2>&1 & pid=$!
sleep 1; kill -TERM $pid; wait $pid 2>/dev/null
[ "$(git status --porcelain)" = "$before" ] || { echo "FAIL interrupt changed the source tree"; exit 1; }
ls "${TMPDIR:-/tmp}"/dq-u83-mut.* >/dev/null 2>&1 && { echo "FAIL temp dir left behind"; exit 1; }
echo "selftest ok"
