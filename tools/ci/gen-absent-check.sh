#!/bin/sh
# The lints must not depend on an exception for ungenerated code. On a copy of the tree (never the tree itself) the generated
# event catalogue is removed: every typed lint must then fail (lockorderlint exit 1 with "unanalysed", the others exit 2), and
# after `make gen-platform` on the copy every lint must pass. The allow file of lockorderlint must hold no row.
# neonlint must also exit 2 while the catalogue is absent.
# LINT_COPY_ROWS=1 adds the two removed rows back to the copy; LINT_NEON_ABSENT_RC0=1 makes neonlint exit 0 while the catalogue is
# absent (mutations: the check must then fail).
set -u
src=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
fail=0
want() { # name want-rc got-rc [text-needed output]
  if [ "$3" -ne "$2" ]; then echo "$1: exit $3, want $2"; fail=1; else echo "$1: exit $3"; fi
}
rows=$(grep -vc '^#\|^[[:space:]]*$' tools/lint/lockorderlint/unanalysed.allow)
[ "$rows" -eq 0 ] || { echo "unanalysed.allow holds $rows row(s), want 0"; fail=1; }
tar -C "$src" --exclude=.git -cf - . | tar -C "$work" -xf -
cd "$work" || exit 2
if [ "${LINT_COPY_ROWS:-}" = 1 ]; then
  printf 'package?\tinternal/platform/events [eventcat]\tmutation\n' >> tools/lint/lockorderlint/unanalysed.allow
  printf 'package?\tinternal/platform/events [dbtest+eventcat]\tmutation\n' >> tools/lint/lockorderlint/unanalysed.allow
fi
rm -f internal/gen/eventcat/*.go
bin=$(mktemp -d "$work/bin.XXXXXX")
for l in lockorderlint cachekeylint tenantctxlint neonlint; do go build -o "$bin/$l" "./tools/lint/$l" || { echo "$l: build failed"; fail=1; }; done
if [ "${LINT_NEON_ABSENT_RC0:-}" = 1 ]; then
  mv "$bin/neonlint" "$bin/neonlint.real"
  printf '#!/bin/sh\n[ -f internal/gen/eventcat/events_gen.go ] || exit 0\nexec "%s" "$@"\n' "$bin/neonlint.real" > "$bin/neonlint"
  chmod +x "$bin/neonlint"
fi
out=$("$bin/lockorderlint" -root . 2>&1); rc=$?
want "lockorderlint, catalogue absent" 1 $rc
printf '%s\n' "$out" | grep -q 'unanalysed [1-9]' || { echo "lockorderlint: no unanalysed item reported"; fail=1; }
for l in cachekeylint tenantctxlint neonlint; do
  "$bin/$l" -root . >/dev/null 2>&1; want "$l, catalogue absent" 2 $?
done
go run ./tools/gen/eventcat -catalog catalogs-snapshot >/dev/null || { echo "generation failed"; fail=1; }
for l in lockorderlint cachekeylint tenantctxlint neonlint; do
  "$bin/$l" -root . >/dev/null 2>&1; want "$l, catalogue generated" 0 $?
done
exit $fail
