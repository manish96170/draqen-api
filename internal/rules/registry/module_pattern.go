package registry

import (
	"fmt"
	"strings"

	"github.com/manish96170/draqen-api/internal/rules/smart"
)

const (
	tokAny   = "*"
	tokRest  = "**"
	tokIndex = "[]"
)

// pattern is a parsed leaf path: literal names, `*`, `[]` and a final `**`.
type pattern struct {
	toks      []string
	wildcards int
}

// parsePattern splits "issue.labels[]" or "step.*.result.body.**" into tokens and checks the shape.
func parsePattern(s string) (pattern, error) {
	var p pattern
	if s == "" || strings.Contains(s, "..") || strings.HasPrefix(s, ".") || strings.HasSuffix(s, ".") {
		return p, fmt.Errorf("bad path %q", s)
	}
	for _, part := range strings.Split(s, ".") {
		name := strings.TrimSuffix(part, tokIndex)
		if name == "" && part != tokIndex || strings.Contains(name, "[") || strings.Contains(name, "]") {
			return p, fmt.Errorf("bad segment %q in %q", part, s)
		}
		if name != "" {
			if name != tokAny && name != tokRest && !validIdent(name) {
				return p, fmt.Errorf("bad name %q in %q", name, s)
			}
			p.toks = append(p.toks, name)
		}
		if part != name {
			p.toks = append(p.toks, tokIndex)
		}
	}
	for i, t := range p.toks {
		if t == tokRest && i != len(p.toks)-1 {
			return p, fmt.Errorf("** must be last in %q", s)
		}
		if t == tokAny || t == tokRest {
			p.wildcards++
		}
	}
	return p, nil
}

func validIdent(s string) bool {
	for i, r := range s {
		ok := r >= 'a' && r <= 'z' || r == '_' || i > 0 && (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return s != ""
}

// match reports whether the path fits the pattern.
func (p pattern) match(path []smart.Seg) bool {
	for i, t := range p.toks {
		if t == tokRest {
			return i < len(path)
		}
		if i >= len(path) {
			return false
		}
		s := path[i]
		switch {
		case t == tokIndex:
			if !s.IsIndex {
				return false
			}
		case s.IsIndex:
			return false
		case t != tokAny && t != s.Name:
			return false
		}
	}
	return len(path) == len(p.toks)
}
