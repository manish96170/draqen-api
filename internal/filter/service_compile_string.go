package filter

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// likeEscape escapes the LIKE metacharacters of a value; the statement says ESCAPE '\'.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func errFTS(key string) error {
	return fmt.Errorf("%w: contains on %s is full text search", ErrNotCompilable, key)
}

func (m *emitter) foldText(s string) string {
	m.fold.Reset()
	return m.fold.String(norm.NFC.String(s))
}

// foldCol is the column side of the case-insensitive comparators: NFC, lower(), then the two folds lower() leaves out (sharp s and
// final sigma). The rest of the Unicode fold table is not reproduced in SQL (documented gap, see the F07-U04 PR).
func foldCol(expr string) string {
	return "replace(replace(lower(normalize(" + expr + ", NFC)), chr(223), 'ss'), chr(962), chr(963))"
}

func cleanText(o any) (string, error) {
	s, ok := o.(string)
	if !ok {
		return "", bad("a string is expected")
	}
	if strings.IndexByte(s, 0) >= 0 || !utf8.ValidString(s) {
		return "", bad("a string value holds a NUL byte or invalid UTF-8")
	}
	return s, nil
}

// cmpBase splits an operator into its positive base and whether it ends in IgnoreCase.
func cmpBase(fd Field, op string) (base string, ci bool) {
	if (op == "contains" || op == "notContains") && fd.CIOnly {
		op += "IgnoreCase"
	}
	ci = strings.HasSuffix(op, "IgnoreCase")
	op = strings.TrimSuffix(op, "IgnoreCase")
	switch op {
	case "neq":
		op = "eq"
	case "nin":
		op = "in"
	case "notStartsWith":
		op = "startsWith"
	case "notEndsWith":
		op = "endsWith"
	case "notContains":
		op = "contains"
	}
	return op, ci
}

// textCmp compiles string and enum comparators. Values are NFC (and folded for the IgnoreCase forms) in Go and bound as parameters.
func (m *emitter) textCmp(fd Field, ref colRef, op string, operand any) (string, error) {
	if (op == "contains" || op == "notContains") && longText[fd.Key] {
		return "", errFTS(fd.Key)
	}
	posOp := positive(op)
	base, ci := cmpBase(fd, op)
	ops, err := operands(op, operand)
	if err != nil {
		return "", err
	}
	col := ref.expr
	if ci {
		col = foldCol(ref.expr)
	}
	vals := make([]string, len(ops))
	for i, o := range ops {
		s, err := cleanText(o)
		if err != nil {
			return "", err
		}
		s = norm.NFC.String(s)
		if ci {
			s = m.foldText(s)
		}
		vals[i] = s
	}
	var pos string
	switch base {
	case "eq", "in":
		pos = col + " = ANY(" + m.b.Arg(vals) + "::text[])"
	default:
		pos = col + " LIKE " + m.b.Arg(likePattern(base, vals[0])) + ` ESCAPE '\'`
	}
	if posOp {
		return pos, nil
	}
	return negate(ref, pos), nil
}

func likePattern(base, v string) string {
	e := likeEscape(v)
	switch base {
	case "startsWith":
		return e + "%"
	case "endsWith":
		return "%" + e
	}
	return "%" + e + "%"
}
