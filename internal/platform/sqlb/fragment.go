package sqlb

import "strings"

type and []Fragment

// And skips empty fragments and wraps each remaining one in parentheses.
func And(fs ...Fragment) Fragment { return and(fs) }

func (a and) Write(b *Builder) string {
	parts := make([]string, 0, len(a))
	for _, f := range a {
		if f == nil {
			continue
		}
		if s := f.Write(b); s != "" {
			parts = append(parts, "("+s+")")
		}
	}
	return strings.Join(parts, " AND ")
}
