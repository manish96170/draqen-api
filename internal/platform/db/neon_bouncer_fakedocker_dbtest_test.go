//go:build dbtest

package db_test

// fakeDocker models the parts of Docker the helper relies on, in files under $FAKE_STATE: ctr.<name> and net.<name> hold the arguments
// (so labels), conn.<net>.<ctr> an attached endpoint. It refuses a name conflict, refuses to remove an attached network, and can fail,
// hang or create late, selected by RUN, NETFAIL and RMFAIL.
const fakeDocker = `#!/bin/sh
S=$FAKE_STATE
echo "$*" >> "$S/log"
for a; do last=$a; done
lab() { sep=""; for k in $(echo "$2" | grep -o '"[^"]*"' | tr -d '"'); do printf '%s%s' "$sep" "$(tr ' ' '\n' < "$1" | grep "^$k=" | head -1 | cut -d= -f2-)"; sep="|"; done; echo; }
list() { K=$(echo "$*" | sed -n 's/.*label=\([^ ]*\).*/\1/p'); for f in "$S"/$1.*; do [ -f "$f" ] && tr ' ' '\n' < "$f" | grep -q "^$K=" && basename "$f" | cut -d. -f2-; done; true; }
rmfail() { case "$RMFAIL" in always) echo "daemon error" >&2; exit 1;; hang) exec sleep 300;; once) [ -f "$S/once" ] || { touch "$S/once"; echo "daemon error" >&2; exit 1; };; esac; }
case "$1" in
ps) case "$*" in *publish=*) echo pgfake;; *) list ctr "$@";; esac;;
inspect) [ -f "$S/ctr.$last" ] || { echo "Error: No such object: $last" >&2; exit 1; }; lab "$S/ctr.$last" "$3";;
rm) rmfail; rm -f "$S/ctr.$last";;
port) echo 127.0.0.1:1;;
exec) exit 1;;
run) while [ "$1" != --name ]; do shift; done; n=$2
  [ -f "$S/ctr.$n" ] && { echo "Conflict. The container name is already in use" >&2; exit 125; }
  case "$RUN" in
  fail) exit 1;;
  late) echo "$*" > "$S/pending"; (sleep 1; mv "$S/pending" "$S/ctr.$n") </dev/null >/dev/null 2>&1 & exec sleep 30;;
  hang) echo "$*" > "$S/ctr.$n"; exec sleep 30;;
  *) echo "$*" > "$S/ctr.$n";; esac;;
network) case "$2" in
  create) [ -f "$S/net.$last" ] && { echo "network with name $last already exists" >&2; exit 1; }
    echo "$*" > "$S/net.$last"; [ "$NETFAIL" = ambiguous ] && exit 1;;
  connect) [ "$NETFAIL" = connect ] && exit 1; touch "$S/conn.$3.$4";;
  disconnect) rm -f "$S/conn.$4.$5";;
  rm) rmfail; ls "$S"/conn."$last".* >/dev/null 2>&1 && { echo "network $last has active endpoints" >&2; exit 1; }
    grep -l -e "--network $last " "$S"/ctr.* >/dev/null 2>&1 && { echo "network $last has active endpoints" >&2; exit 1; }
    rm -f "$S/net.$last";;
  ls) list net "$@";;
  inspect) [ -f "$S/net.$last" ] || { echo "Error: No such network: $last" >&2; exit 1; }
    case "$4" in *range*) for f in "$S"/conn."$last".*; do [ -f "$f" ] && basename "$f" | cut -d. -f3-; done; true;; *) lab "$S/net.$last" "$4";; esac;;
  esac;;
esac
exit 0
`
