#!/bin/sh
# Mutation check of the loaders of typedkit and lockorderlint (F00-U103). The tests of both packages must first pass unmutated
# (a broken toolchain or GOFLAGS fails the run with BASELINE). Each mutation edits a copy of the tree and the named test must then
# fail with its own "--- FAIL: <test>" line; a build failure or an unrelated failure is not a kill. Exit 1 when a mutation survives,
# does not apply, or the baseline fails. Prints the kill list.
set -u
src=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -C "$src" --exclude=.git -cf - . | tar -C "$work" -xf -
cd "$work" || exit 2
bad=0
for p in typedkit lockorderlint; do
  if ! out=$(go test -count=1 "./tools/lint/$p" 2>&1); then echo "BASELINE   $p: unmutated tests fail here:"; printf '%s\n' "$out" | tail -5; exit 1; fi
done
mutate() { # name file perl-expression package expected-test
  cp "$2" "$2.orig"
  perl -0pi -e "$3" "$2"
  if cmp -s "$2" "$2.orig"; then echo "NOT APPLIED $1"; bad=1
  else
    out=$(go test -count=1 "$4" 2>&1); rc=$?
    if [ $rc -eq 0 ]; then echo "SURVIVED   $1"; bad=1
    elif printf '%s\n' "$out" | grep -q -- "--- FAIL: $5"; then echo "killed     $1"
    else echo "SURVIVED   $1 (failed without --- FAIL: $5)"; printf '%s\n' "$out" | tail -3; bad=1; fi
  fi
  mv "$2.orig" "$2"
}
t=tools/lint/typedkit/load.go; l=tools/lint/lockorderlint/load.go; r=tools/lint/lockorderlint/run.go
mutate "typedkit: first error only" $t 's/strings\.Join\(l\.errs, /strings.Join(l.errs[:1], /' ./tools/lint/typedkit TestEveryTypeErrorIsReturned
mutate "typedkit: truncate at 10" $t 's/sort\.Strings\(l\.errs\)\n/sort.Strings(l.errs)\n\tif len(l.errs) > 10 {\n\t\tl.errs = l.errs[:10]\n\t}\n/' ./tools/lint/typedkit TestNoTruncation
mutate "typedkit: drop errors when export resolution fails" $t 's/if len\(l\.errs\) > 0 \{\n\t\t\terr = [^\n]*\n\t\t\}\n//' ./tools/lint/typedkit TestExportFailureKeepsGeneratedDiagnostic
mutate "lockorderlint: nil error with type errors" $l 's/return nil, nil, l\.failure\(len\(w\.Pkgs\)\)/return w, l.errs, nil/' ./tools/lint/lockorderlint TestEveryTypeErrorIsReturned
mutate "lockorderlint: second error of a package dropped" $l 's/all = append\(all, es\.\.\.\)/all = append(all, es[:1]...)/' ./tools/lint/lockorderlint TestEveryTypeErrorIsReturned
mutate "lockorderlint: stop at the first failing configuration" $r 's/fails = append\(fails, msg\)\n\t\t\tcontinue/return res, errors.New(msg)/' ./tools/lint/lockorderlint TestEveryBuildConfigurationIsReported
mutate "lockorderlint: later load failure drops earlier errors" $r 's/return res, withFailures\(fails, err\)/return res, err/' ./tools/lint/lockorderlint TestLaterLoadFailureKeepsEarlierConfigurationErrors
exit $bad
