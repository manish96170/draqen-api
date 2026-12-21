package filter

import (
	"sort"
	"strings"
)

// PrintOpts configures Print. Custom resolves custom_fields.<key> definitions; without it a document with custom fields is not printable.
type PrintOpts struct {
	Custom CustomFields
}

// Print emits the canonical query text of a filter document (F07 8.4.5): fields in registry order, and flat with spaces, or groups in
// parentheses, lists comma-joined, quoting only when needed, durations in ISO form. The text is parsed back and compared with
// Normalize(ast); when they differ (an empty in list, a title contains, a field with a quantifier and a comparator at once, ...) Print
// returns ErrNotPrintable, so Parse(Print(a)) == Normalize(a) holds for every document it prints.
func Print(e Entity, ast AST, o PrintOpts) (string, error) {
	if !e.Valid() {
		return "", ErrNotPrintable
	}
	n := Normalize(ast)
	sc := qscope{fields: Registry(e), custom: SupportsCustom(e), defs: o.Custom}
	for _, withCmp := range []bool{false, true} {
		pr := printer{bare: countSearch(n) <= 1, e: e, o: o, withCmp: withCmp}
		terms, ok := pr.object(sc, n, 0)
		text := strings.Join(terms, " ")
		if !ok || len(text) > MaxQueryLength {
			continue
		}
		back := Parse(e, text, ParseOpts{Custom: o.Custom})
		if len(back.Diagnostics) == 0 && string(Canonical(back.AST)) == string(Canonical(n)) {
			return text, nil
		}
	}
	return "", ErrNotPrintable
}

type printer struct {
	bare bool
	e    Entity
	o    PrintOpts
	// withCmp writes the comparators of one key object as one f.with:( ... ) term. Normalize keeps such an object as one conjunct,
	// whereas separate terms are merged by sort order, which can group them differently (Print tries the flat form first).
	withCmp bool
}

func countSearch(v any) int {
	n := 0
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if k == "search" {
				n++
			}
			n += countSearch(x)
		}
	case []any:
		for _, x := range t {
			n += countSearch(x)
		}
	}
	return n
}

// object renders the terms of one filter object: its keys in registry order, then and, then or. depth counts the enclosing groups.
func (pr printer) object(sc qscope, obj map[string]any, depth int) ([]string, bool) {
	var out []string
	for _, k := range orderedKeys(sc, obj) {
		var ts []string
		var ok bool
		switch k {
		case "and":
			ts, ok = pr.and(sc, obj[k], depth)
		case "or":
			ts, ok = pr.or(sc, obj[k], depth)
		default:
			ts, ok = pr.field(sc, k, obj[k], depth)
		}
		if !ok {
			return nil, false
		}
		out = append(out, ts...)
	}
	return out, true
}

func orderedKeys(sc qscope, obj map[string]any) []string {
	pos := map[string]int{}
	for i, f := range sc.fields {
		pos[f.Key] = i
	}
	rank := func(k string) int {
		switch i, ok := pos[k]; {
		case k == "and":
			return 1 << 20
		case k == "or":
			return 1<<20 + 1
		case ok:
			return i
		}
		return 1 << 19
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if ri, rj := rank(keys[i]), rank(keys[j]); ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	return keys
}

func (pr printer) and(sc qscope, v any, depth int) ([]string, bool) {
	var out []string
	for _, el := range asList(v) {
		m, ok := el.(map[string]any)
		if !ok {
			return nil, false
		}
		ts, ok := pr.object(sc, m, depth)
		if !ok || len(ts) == 0 {
			return nil, false
		}
		out = append(out, ts...)
	}
	return out, len(out) > 0
}

// or renders one parenthesised group of alternatives; and binds tighter than OR, so an alternative needs no parentheses of its own.
func (pr printer) or(sc qscope, v any, depth int) ([]string, bool) {
	var alts []string
	for _, el := range asList(v) {
		m, ok := el.(map[string]any)
		if !ok || depth+1 > MaxQueryNesting {
			return nil, false
		}
		ts, ok := pr.object(sc, m, depth+1)
		if !ok || len(ts) == 0 {
			return nil, false
		}
		alts = append(alts, strings.Join(ts, " "))
	}
	if len(alts) < 2 {
		return nil, false
	}
	return []string{"(" + strings.Join(alts, " OR ") + ")"}, true
}
