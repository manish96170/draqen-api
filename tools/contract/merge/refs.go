package merge

import (
	"regexp"
	"strings"
)

var fileRef = regexp.MustCompile(`^[A-Za-z0-9_.-]+\.yaml$`)

// refs rewrites the $ref values of one fragment: "<file>.yaml#/components/..." and "#/components/..." both become "#/components/...".
// Every target must exist in the fragment it names (RULE-3); anything else is a problem. The input tree is not changed.
type refs struct {
	frags map[string]Fragment
	c     *collector
}

func (r refs) rewrite(v any, file, loc string) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if s, ok := x.(string); ok && k == "$ref" {
				out[k] = r.one(s, file, loc)
				continue
			}
			out[k] = r.rewrite(x, file, loc+"/"+k)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = r.rewrite(x, file, loc)
		}
		return out
	}
	return v
}

func (r refs) one(ref, file, loc string) string {
	target, ptr, ok := strings.Cut(ref, "#")
	if !ok || !strings.HasPrefix(ptr, "/components/") || (target != "" && !fileRef.MatchString(target)) {
		r.c.add(CodeRefUnsupported, "%s: %s (%s)", file, ref, loc)
		return ref
	}
	if target == "" {
		target = file
	}
	f, found := r.frags[target]
	if !found || !pointerExists(f.Doc, ptr) {
		r.c.add(CodeRefDangling, "%s: %s (%s)", file, ref, loc)
		return ref
	}
	return "#" + ptr
}

func pointerExists(doc any, ptr string) bool {
	for _, seg := range strings.Split(strings.TrimPrefix(ptr, "/"), "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		switch t := doc.(type) {
		case map[string]any:
			next, ok := t[seg]
			if !ok {
				return false
			}
			doc = next
		default:
			return false
		}
	}
	return true
}

// collect returns every $ref string below v.
func collect(v any, into func(string)) {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "$ref" {
				into(s)
				continue
			}
			collect(x, into)
		}
	case []any:
		for _, x := range t {
			collect(x, into)
		}
	}
}

// aliasCycles reports pure alias components ({$ref: ...} only) that lead back to themselves.
func aliasCycles(comps map[string]any, c *collector) {
	for kind, items := range comps {
		m, _ := items.(map[string]any)
		for name := range m {
			cur, seen := "#/components/"+kind+"/"+name, map[string]bool{}
			for {
				if seen[cur] {
					c.add(CodeRefCycle, "%s", "#/components/"+kind+"/"+name)
					break
				}
				seen[cur] = true
				next, ok := aliasOf(comps, cur)
				if !ok {
					break
				}
				cur = next
			}
		}
	}
}

func aliasOf(comps map[string]any, ref string) (string, bool) {
	parts := strings.Split(strings.TrimPrefix(ref, "#/components/"), "/")
	if len(parts) != 2 {
		return "", false
	}
	items, _ := comps[parts[0]].(map[string]any)
	m, _ := items[parts[1]].(map[string]any)
	s, ok := m["$ref"].(string)
	if !ok || len(m) != 1 {
		return "", false
	}
	return s, true
}
