#!/bin/sh
# Mutation check of the loaders of typedkit and lockorderlint (F00-U103). Each mutation edits a copy of the tree and its package
# tests must then fail; a mutation that does not apply, or whose tests still pass, makes the script exit 1. Prints the kill list.
set -u
src=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -C "$src" --exclude=.git -cf - . | tar -C "$work" -xf -
cd "$work" || exit 2
bad=0
mutate() { # name file perl-expression package
  cp "$2" "$2.orig"
  perl -0pi -e "$3" "$2"
  if cmp -s "$2" "$2.orig"; then echo "NOT APPLIED $1"; bad=1
  elif go test "$4" >/dev/null 2>&1; then echo "SURVIVED   $1"; bad=1
  else echo "killed     $1"; fi
  mv "$2.orig" "$2"
}
t=tools/lint/typedkit/load.go; l=tools/lint/lockorderlint/load.go; r=tools/lint/lockorderlint/run.go
mutate "typedkit: first error only" $t 's/strings\.Join\(l\.errs, /strings.Join(l.errs[:1], /' ./tools/lint/typedkit
mutate "typedkit: truncate at 10" $t 's/sort\.Strings\(l\.errs\)\n/sort.Strings(l.errs)\n\tif len(l.errs) > 10 {\n\t\tl.errs = l.errs[:10]\n\t}\n/' ./tools/lint/typedkit
mutate "typedkit: drop errors when export resolution fails" $t 's/if len\(l\.errs\) > 0 \{\n\t\t\terr = [^\n]*\n\t\t\}\n//' ./tools/lint/typedkit
mutate "lockorderlint: nil error with type errors" $l 's/return nil, nil, l\.failure\(len\(w\.Pkgs\)\)/return w, l.errs, nil/' ./tools/lint/lockorderlint
mutate "lockorderlint: second error of a package dropped" $l 's/all = append\(all, es\.\.\.\)/all = append(all, es[:1]...)/' ./tools/lint/lockorderlint
mutate "lockorderlint: stop at the first failing configuration" $r 's/fails = append\(fails, ("\["\+c\.name\(\)\+"\] "\+tc\.Error\(\))\)\n\t\t\tcontinue/return res, errors.New($1)/' ./tools/lint/lockorderlint
exit $bad
