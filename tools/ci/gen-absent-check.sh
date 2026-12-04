#!/bin/sh
# The lints must not depend on an exception for ungenerated code. On a copy of the tree (never the tree itself) the generated
# event catalogue is removed: every typed lint must then fail (every one exits 2), and
# after `make gen-platform` on the copy every lint must pass. The allow file of lockorderlint must hold no row (checked on the copy, after the LINT_COPY_ROWS mutation).
# Each lint must also say why: its output must name the missing generated package, so an unrelated tool failure cannot pass.
# Mutations (the check must then fail): LINT_COPY_ROWS=1 adds the two removed rows back to the copy; LINT_ABSENT_MUTANT=<lint>:<rc>
# replaces that lint, while the catalogue is absent, by one that prints an unrelated message and exits <rc>.
set -u
src=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
want() { # name want-rc got-rc [text-needed output]
  if [ "$3" -ne "$2" ]; then echo "$1: exit $3, want $2"; fail=1; else echo "$1: exit $3"; fi
}
tar -C "$src" --exclude=.git -cf - . | tar -C "$work" -xf -
cd "$work" || exit 2
if [ "${LINT_COPY_ROWS:-}" = 1 ]; then
  printf 'package?\tinternal/platform/events [eventcat]\tmutation\n' >> tools/lint/lockorderlint/unanalysed.allow
  printf 'package?\tinternal/platform/events [dbtest+eventcat]\tmutation\n' >> tools/lint/lockorderlint/unanalysed.allow
fi
rows=$(grep -vc '^#\|^[[:space:]]*$' tools/lint/lockorderlint/unanalysed.allow)
[ "$rows" -eq 0 ] || { echo "unanalysed.allow holds $rows row(s), want 0"; fail=1; }
rm -f internal/gen/eventcat/*.go
bin=$(mktemp -d "$work/bin.XXXXXX")
for l in lockorderlint cachekeylint tenantctxlint neonlint; do go build -o "$bin/$l" "./tools/lint/$l" || { echo "$l: build failed"; fail=1; }; done
if [ -n "${LINT_ABSENT_MUTANT:-}" ]; then
  m=${LINT_ABSENT_MUTANT%%:*}
  mv "$bin/$m" "$bin/$m.real"
  printf '#!/bin/sh\n[ -f internal/gen/eventcat/events_gen.go ] || { echo unrelated artificial tool failure; exit %s; }\nexec "%s" "$@"\n' "${LINT_ABSENT_MUTANT#*:}" "$bin/$m.real" > "$bin/$m"
  chmod +x "$bin/$m"
fi
out=$("$bin/lockorderlint" -root . 2>&1); rc=$?
want "lockorderlint, catalogue absent" 2 $rc
printf '%s\n' "$out" | grep -q 'could not import .*internal/gen/eventcat' || { echo "lockorderlint: output does not name the ungenerated package"; fail=1; }
for l in cachekeylint tenantctxlint neonlint; do
  out=$("$bin/$l" -root . 2>&1); want "$l, catalogue absent" 2 $?
  printf '%s\n' "$out" | grep -q 'which is not generated' || { echo "$l: output does not name the ungenerated package"; fail=1; }
done
go run ./tools/gen/eventcat -catalog catalogs-snapshot >/dev/null || { echo "generation failed"; fail=1; }
for l in lockorderlint cachekeylint tenantctxlint neonlint; do
  "$bin/$l" -root . >/dev/null 2>&1; want "$l, catalogue generated" 0 $?
done
exit $fail
