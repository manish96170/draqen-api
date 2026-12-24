package filter

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// foldText is the fold of F07 4.2: Unicode NFC, then simple case folding (cases.Fold), not the database's locale-bound lower().
func (r *run) foldText(s string) string {
	r.fold.Reset()
	return r.fold.String(norm.NFC.String(s))
}

// strCmp compares strings on code points after NFC (F07 4.2). The case-insensitive comparators fold both sides. `contains` and
// `notContains` on a ci_only field (title) are case-insensitive, and on long text (full text search in SQL) they are Unknown.
func (r *run) strCmp(fd Field, op string, operand, val any) (Tri, error) {
	if val == nil {
		return nullResult(op), nil
	}
	s, ok := val.(string)
	if !ok {
		return TriUnknown, badSnap(fd.Key)
	}
	if (op == "contains" || op == "notContains") && longText[fd.Key] {
		return TriUnknown, nil
	}
	if (op == "contains" || op == "notContains") && fd.CIOnly {
		op += "IgnoreCase"
	}
	ops, err := operands(op, operand)
	if err != nil {
		return TriUnknown, err
	}
	if err := r.charge(1 + len(s)/256); err != nil {
		return TriUnknown, err
	}
	ci := strings.HasSuffix(op, "IgnoreCase")
	have := norm.NFC.String(s)
	if ci {
		have = r.foldText(s)
	}
	hit := false
	for _, o := range ops {
		w, ok := o.(string)
		if !ok {
			return TriUnknown, bad("a string is expected")
		}
		if err := r.charge(1 + len(w)/256); err != nil {
			return TriUnknown, err
		}
		if ci {
			w = r.foldText(w)
		} else {
			w = norm.NFC.String(w)
		}
		hit = hit || strHit(op, have, w)
	}
	return triOf(hit == positive(op)), nil
}

func strHit(op, have, w string) bool {
	switch op {
	case "startsWith", "notStartsWith":
		return strings.HasPrefix(have, w)
	case "endsWith", "notEndsWith":
		return strings.HasSuffix(have, w)
	case "contains", "notContains", "containsIgnoreCase", "notContainsIgnoreCase":
		return strings.Contains(have, w)
	}
	return have == w
}
