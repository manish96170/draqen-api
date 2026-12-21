package filter

import "strings"

func (pr printer) cmpText(fd Field, op string, v any) (string, bool) {
	name := fieldName(fd)
	if verbatimOp(fd, op, v) {
		return verbatimText(name, op, v)
	}
	switch op {
	case "null":
		b, ok := v.(bool)
		if !ok {
			return "", false
		}
		return map[bool]string{true: "no:", false: "has:"}[b] + name, true
	case "in", "nin":
		vals, ok := listText(fd, v)
		if !ok {
			return "", false
		}
		return name + map[string]string{"in": eqSep(fd), "nin": "!="}[op] + strings.Join(vals, ","), true
	case "lt", "lte", "gt", "gte":
		s, ok := valueText(v)
		return name + map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[op] + s, ok
	}
	s, ok := valueText(v)
	if !ok {
		return "", false
	}
	return textOp(pr, fd, name, op, s, v)
}

func listText(fd Field, v any) ([]string, bool) {
	l := asList(v)
	out := make([]string, 0, len(l))
	for _, x := range l {
		s, ok := valueText(x)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, len(out) > 0
}

// eqSep is the separator of an equality: ":" means "contains the word" on string fields, so they use "=".
func eqSep(fd Field) string {
	if fd.Type == TString {
		return "="
	}
	return ":"
}

// textTerms maps a scalar comparator to its canonical text: prefix, separator.
var textTerms = map[string][2]string{
	"neq": {"", "!="}, "eqIgnoreCase": {"", ".eqi:"}, "neqIgnoreCase": {"-", ".eqi:"}, "containsIgnoreCase": {"", ":"},
	"notContainsIgnoreCase": {"", "!:"}, "contains": {"", ".contains:"}, "notContains": {"-", ".contains:"},
	"startsWith": {"", ".starts:"}, "notStartsWith": {"-", ".starts:"}, "endsWith": {"", ".ends:"}, "notEndsWith": {"-", ".ends:"},
}

func textOp(pr printer, fd Field, name, op, s string, v any) (string, bool) {
	if op == "eq" {
		return name + eqSep(fd) + s, true
	}
	if fd.Type == TFTS {
		return pr.search(name, op, v)
	}
	t, ok := textTerms[op]
	if !ok {
		return "", false
	}
	if fd.CIOnly && (op == "contains" || op == "notContains") {
		t[1] = ".rcontains:"
	}
	return t[0] + name + t[1] + s, true
}

// search renders the FTS key: a lone plain word prints bare (`login`), anything else as search:"...".
func (pr printer) search(name, op string, v any) (string, bool) {
	s, ok := v.(string)
	if !ok || op != "contains" && op != "notContains" {
		return "", false
	}
	neg := ""
	if op == "notContains" {
		neg = "-"
	}
	if neg == "" && pr.bare && plainWord(s) {
		return s, true
	}
	return neg + name + ":" + quote(s), true
}

func plainWord(s string) bool {
	switch s {
	case "OR", "or", "AND", "and", "NOT", "not", "has", "no", "is":
	default:
		return wordSafe(s) && s[0] != '-' && !strings.HasPrefix(s, "||") && !strings.HasPrefix(s, "&&")
	}
	return false
}
