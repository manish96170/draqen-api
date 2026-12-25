package visibility

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// Predicate is the opaque SQL predicate of a Composed. It is a struct with unexported fields (not an interface): an interface with an
// unexported method can still be forged by embedding it in a type that overrides Write, a struct cannot. Only this package fills core, so
// no other package can build a Predicate; the zero value writes FALSE. And adds caller conjuncts, never anything else.
type Predicate struct {
	core  sqlb.Fragment
	extra []sqlb.Fragment
}

// Write renders the predicate. Placeholders are numbered by b: the composed predicate first, then each And conjunct in order. A conjunct
// whose text is not closed (see closedText) turns the whole predicate into FALSE before anything is written.
func (p Predicate) Write(b *sqlb.Builder) string {
	if isNil(p.core) {
		return "FALSE"
	}
	var extra []sqlb.Fragment
	for _, f := range p.extra {
		if isNil(f) {
			continue
		}
		s, _ := sqlb.Bind(f, 1)
		if s == "" {
			continue
		}
		if !closedText(s) {
			return "FALSE"
		}
		extra = append(extra, f)
	}
	base := p.core.Write(b)
	switch {
	case base == "":
		return "FALSE"
	case len(extra) == 0:
		return base
	}
	parts := []string{"(" + base + ")"}
	for _, f := range extra {
		parts = append(parts, "("+f.Write(b)+")")
	}
	return strings.Join(parts, " AND ")
}

// And returns the conjunction p AND f. The composed predicate always stays a parenthesised conjunct, so f can narrow it but never OR with,
// replace or wrap it. f is the caller's own text and its meaning is the caller's (the F07 compiler builds it from the validated filter
// AST, never from user text); what the platform guarantees is only that f cannot escape its parentheses: unbalanced parentheses, comments,
// semicolons, quotes left open, dollar quoting, backslashes, and a top level comma, UNION, INTERSECT or EXCEPT make the result FALSE.
func (p Predicate) And(f sqlb.Fragment) Predicate {
	out := Predicate{core: p.core, extra: make([]sqlb.Fragment, 0, len(p.extra)+1)}
	return Predicate{core: out.core, extra: append(append(out.extra, p.extra...), f)}
}

func closedText(s string) bool {
	if strings.ContainsRune(s, '\\') {
		return false
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c < 0x20 && c != '\t' && c != '\n' && c != '\r', c == '\\', c == ';':
			return false
		case c == '\'' || c == '"':
			end := quoteEnd(s, i)
			if end < 0 {
				return false
			}
			i = end
		case c == '-' && i+1 < len(s) && s[i+1] == '-', c == '/' && i+1 < len(s) && s[i+1] == '*':
			return false
		case c == '$' && i+1 < len(s) && (s[i+1] == '$' || letter(s[i+1])):
			return false
		case c == '(':
			depth++
		case c == ')':
			if depth--; depth < 0 {
				return false
			}
		case c == ',' && depth == 0:
			return false
		case letter(c):
			j := i
			for j < len(s) && (letter(s[j]) || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			if w := strings.ToLower(s[i:j]); depth == 0 && (w == "union" || w == "intersect" || w == "except") {
				return false
			}
			i = j - 1
		}
	}
	return depth == 0
}

func letter(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// quoteEnd is the index of the quote closing the one at s[i] (a doubled quote is an escape), or -1.
func quoteEnd(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		if s[j] != s[i] {
			continue
		}
		if j+1 < len(s) && s[j+1] == s[i] {
			j++
			continue
		}
		return j
	}
	return -1
}
