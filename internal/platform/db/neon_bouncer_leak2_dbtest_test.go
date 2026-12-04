//go:build dbtest

package db_test

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Partial and ambiguous creation: the CLI reported failure although the object exists, or connect or run failed.
func TestBouncerCleansPartialCreation(t *testing.T) {
	for _, env := range []string{"NETFAIL=ambiguous", "NETFAIL=connect", "RUN=fail"} {
		t.Run(env, func(t *testing.T) {
			c := runChild(t, []string{"DQ_U102_FAULT=fatal", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4), env}, "", nil)
			if !strings.Contains(c.logs, "network create") || len(c.left(t)) != 0 {
				t.Fatalf("remaining %v\n%s", c.left(t), c.logs)
			}
		})
	}
}

// A creation still in flight (network or container) when the signal or the timeout arrives: the late record is found by the run token.
// A daemon that completes later than the 3 s reconciliation window is outside what this helper can clean (the reaper's job).
func TestBouncerCleansCreateInFlight(t *testing.T) {
	for _, tc := range []struct {
		name, wait string
		env        []string
		sig        os.Signal
	}{
		{"sigint-late", "pending", []string{"RUN=late"}, os.Interrupt}, {"sigterm-hang", "ctr.*", []string{"RUN=hang"}, syscall.SIGTERM},
		{"sigint-net-hang", "net.*", []string{"NETFAIL=hang"}, os.Interrupt},
		{"timeout-late", "", []string{"RUN=late", "DQ_U102_RUNTO=300ms"}, nil}, {"timeout-hang", "", []string{"RUN=hang", "DQ_U102_RUNTO=300ms"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := append([]string{"DQ_U102_FAULT=skip", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4)}, tc.env...)
			c := runChild(t, env, tc.wait, tc.sig)
			if tc.sig != nil && !c.signaled(tc.sig.(syscall.Signal)) {
				t.Fatalf("child outcome %v\n%s", c.err, c.out)
			}
			time.Sleep(2 * time.Second)
			if l := c.left(t); len(l) != 0 || !strings.Contains(c.logs, "network create") {
				t.Fatalf("remaining %v\n%s", l, c.logs)
			}
		})
	}
}

// Removal failures are retried, bounded, and reported; they are never silent.
func TestBouncerCleanupFailureIsRetriedBoundedAndReported(t *testing.T) {
	base := []string{"DQ_U102_FAULT=skip", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4)}
	c := runChild(t, append(base, "RMFAIL=once"), "", nil)
	if !c.exited(0) || len(c.left(t)) != 0 {
		t.Fatalf("one transient failure must be retried: %v %v\n%s", c.err, c.left(t), c.out)
	}
	for _, mode := range []string{"always", "hang"} {
		c = runChild(t, append(base, "RMFAIL="+mode, "DQ_U102_CLEANTO=1s"), "", nil)
		if c.exited(0) || !strings.Contains(c.out, "bouncer cleanup failed") {
			t.Fatalf("%s: failure not reported: %v\n%s", mode, c.err, c.out)
		}
	}
}

// Another subscriber of the same signal must not turn the termination into a plain exit: the child still dies from the signal.
func TestBouncerSignalWithOtherSubscriber(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM} {
		c := runChild(t, []string{"DQ_U102_FAULT=wait", "DQ_U102_SUB=1", "DRAQEN_TEST_CONTAINER_PREFIX=dq-u102-" + mustHex(4)}, "hook", sig)
		if !c.signaled(sig) || len(c.left(t)) != 0 {
			t.Fatalf("outcome %v, remaining %v\n%s", c.err, c.left(t), c.out)
		}
	}
}

// fakeDocker models the parts of Docker the helper relies on, in files under $FAKE_STATE: ctr.<name> and net.<name> hold "ID=<id> <args>"
// (so labels), conn.<net>.<ctr> an endpoint. Objects are addressed by name or full id like Docker does. It refuses a name conflict, a
// connect to a missing network and removal of an attached network, and can fail, hang, swap an object or create late, selected by RUN,
// NETFAIL, RMFAIL, SWAP and LATE.
const fakeDocker = `#!/bin/sh
S=$FAKE_STATE
echo "$*" >> "$S/log"
for a; do last=$a; done
newid() { od -An -N32 -tx1 /dev/urandom | tr -d ' \n'; }
fnd() { f=$(grep -l -e "ID=$2 " "$S"/$1.* 2>/dev/null | head -1); [ -z "$f" ] && [ -f "$S/$1.$2" ] && f="$S/$1.$2"; echo "$f"; }
nm() { basename "$1" | cut -d. -f2-; }
lab() { sep=""; for k in $(echo "$2" | grep -o '"[^"]*"' | tr -d '"'); do printf '%s%s' "$sep" "$(tr ' ' '\n' < "$1" | grep "^$k=" | head -1 | cut -d= -f2-)"; sep="|"; done; echo; }
lsfail() { case "$LSFAIL" in always) echo "daemon error" >&2; exit 1;; once) [ -f "$S/lsonce" ] || { touch "$S/lsonce"; echo "daemon error" >&2; exit 1;};; esac; }
shortid() { case "$*" in *--no-trunc*) cat;; *) cut -c1-12;; esac; }
list() { lsfail; K=$(echo "$*" | sed -n 's/.*label=\([^ ]*\).*/\1/p'); for f in "$S"/$1.*; do [ -f "$f" ] && tr ' ' '\n' < "$f" | grep -q "^$K$" && printf '%s %s\n' "$(sed 's/^ID=\([0-9a-f]*\) .*/\1/' "$f" | shortid "$@")" "$(nm "$f")"; done; true; }
rmfail() { case "$RMFAIL" in always) echo "daemon error" >&2; exit 1;; hang) exec sleep 300;; once) [ -f "$S/once" ] || { touch "$S/once"; echo "daemon error" >&2; exit 1;};; esac; }
case "$1" in
ps) case "$*" in *publish=*) echo "pgfakeid pgfake";; *) list ctr "$@";; esac;;
inspect) f=$(fnd ctr "$last"); [ -n "$f" ] || { echo "Error: No such object: $last" >&2; exit 1; }; lab "$f" "$3"
  [ -n "$SWAP" ] && { [ -f "$S/inspected" ] && echo "ID=foreign foreign" > "$f"; touch "$S/inspected"; };;
rm) rmfail; f=$(fnd ctr "$last"); [ -n "$f" ] || { echo "Error: No such container: $last" >&2; exit 1; }; rm -f "$f" "$S"/conn.*."$(nm "$f")";;
port) echo 127.0.0.1:1;;
exec) exit 1;;
run) while [ "$1" != --name ]; do shift; done; n=$2; id=$(newid)
  nf=$(fnd net "$(echo "$*" | sed -n 's/.*--network \([^ ]*\) .*/\1/p')"); [ -n "$nf" ] || { echo "network not found" >&2; exit 125; }
  [ -f "$S/ctr.$n" ] && { echo "Conflict. The container name is already in use" >&2; exit 125; }
  case "$RUN" in
  fail) exit 1;;
  errafter) echo "ID=$id $*" > "$S/ctr.$n"; echo "$id"; exit 1;;
  quiet) echo "ID=$id $*" > "$S/ctr.$n"; touch "$S/conn.$(nm "$nf").$n"; exit 0;;
  late) echo "ID=$id $*" > "$S/pending"; (sleep "${LATE:-1}"; mv "$S/pending" "$S/ctr.$n") </dev/null >/dev/null 2>&1 & exec sleep 30;;
  hang) echo "ID=$id $*" > "$S/ctr.$n"; exec sleep 30;;
  *) echo "ID=$id $*" > "$S/ctr.$n"; touch "$S/conn.$(nm "$nf").$n"; echo "$id";; esac;;
network) case "$2" in
  create) [ -f "$S/net.$last" ] && { echo "network with name $last already exists" >&2; exit 1; }; id=$(newid)
    echo "ID=$id $*" > "$S/net.$last"; case "$NETFAIL" in ambiguous) exit 1;; quiet) exit 0;; hang) exec sleep 30;; esac; echo "$id";;
  connect) [ -n "$NOCONNECT" ] && exit 0; nf=$(fnd net "$3"); [ -n "$nf" ] || { echo "network $3 not found" >&2; exit 1; }; [ "$NETFAIL" = connect ] && exit 1
    c=$4; [ "$c" = pgfakeid ] && c=pgfake; touch "$S/conn.$(nm "$nf").$c";;
  disconnect) nf=$(fnd net "$4"); [ -n "$nf" ] || exit 1; c=$5; [ "$c" = pgfakeid ] && c=pgfake; rm -f "$S/conn.$(nm "$nf").$c";;
  rm) rmfail; nf=$(fnd net "$last"); [ -n "$nf" ] || { echo "Error: No such network: $last" >&2; exit 1; }
    ls "$S"/conn."$(nm "$nf")".* >/dev/null 2>&1 && { echo "network $(nm "$nf") has active endpoints" >&2; exit 1; }; rm -f "$nf";;
  ls) list net "$@";;
  inspect) nf=$(fnd net "$last"); [ -n "$nf" ] || { echo "Error: No such network: $last" >&2; exit 1; }
    case "$4" in *range*) for f in "$S"/conn."$(nm "$nf")".*; do [ -f "$f" ] && basename "$f" | cut -d. -f3-; done; true;; *) lab "$nf" "$4"; [ -n "$SWAPNET" ] && { [ -f "$S/inspectedn" ] && echo "ID=foreign foreign" > "$nf"; touch "$S/inspectedn"; };; esac;;
  esac;;
esac
exit 0
`
