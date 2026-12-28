package richtext

import (
	"strings"
	"unicode/utf8"
)

// clipBudget is the number of characters an excerpt may still use; cut records that content was dropped.
type clipBudget struct {
	left int
	cut  bool
}

// clip returns a copy of n limited to the budget: text is cut at a rune boundary (marks kept) and ends with an ellipsis,
// a leaf costs the runes ToText gives it (at least one) and is dropped when it does not fit, every separator ToText writes
// between blocks, items and cells costs one, and lists, tables and quotes keep a prefix of their children. The result is
// built from whole nodes, so it never holds partial markup; nil means nothing of n fits.
func clip(n map[string]any, b *clipBudget) (map[string]any, bool) {
	if b.left <= 0 {
		b.cut = true
		return nil, false
	}
	if n["type"] == "text" {
		return clipText(n, b), true
	}
	raw, has := n["content"].([]any)
	if !has {
		cost := max(1, utf8.RuneCountInString(textOf(n)))
		if cost > b.left {
			b.cut = true
			return nil, false
		}
		b.left -= cost
		return n, true
	}
	var kids []any
	for i, k := range raw {
		if i > 0 && hasSeparator(n) {
			b.left--
		}
		if b.left <= 0 {
			b.cut = true
			break
		}
		if c, ok := clip(asMap(k), b); ok {
			kids = append(kids, c)
		}
	}
	if len(kids) == 0 {
		return nil, false
	}
	c := make(map[string]any, len(n))
	for k, v := range n {
		c[k] = v
	}
	c["content"] = kids
	return c, true
}

func clipText(n map[string]any, b *clipBudget) map[string]any {
	s, _ := n["text"].(string)
	r := []rune(s)
	if len(r) <= b.left {
		b.left -= len(r)
		return n
	}
	c := make(map[string]any, len(n))
	for k, v := range n {
		c[k] = v
	}
	c["text"] = strings.TrimRight(string(r[:b.left]), " \t\n") + ellipsis
	b.left, b.cut = 0, true
	return c
}

// hasSeparator reports whether ToText writes a separator between the children of n (see textOf).
func hasSeparator(n map[string]any) bool {
	switch n["type"] {
	case "paragraph", "heading", "codeBlock":
		return false
	}
	return true
}
