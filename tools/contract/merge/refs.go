package merge

import (
	"path"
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
			if d, ok := x.(map[string]any); ok && k == "discriminator" {
				out[k] = r.discriminator(d, file, loc+"/"+k)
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
	if target != "" {
		target = path.Clean(target)
	}
	if !ok || len(pointerSegments(ptr)) < 3 || !strings.HasPrefix(ptr, "/components/") || (target != "" && !fileRef.MatchString(target)) {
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

// discriminator rewrites the values of discriminator.mapping: a bare schema name stays, a "<file>.yaml#/components/..." reference
// is rewritten like a $ref, anything else is unsupported.
func (r refs) discriminator(d map[string]any, file, loc string) map[string]any {
	out := make(map[string]any, len(d))
	for k, v := range d {
		out[k] = v
	}
	mapping, ok := d["mapping"].(map[string]any)
	if !ok {
		return out
	}
	nm := make(map[string]any, len(mapping))
	for k, v := range mapping {
		s, isStr := v.(string)
		switch {
		case !isStr:
			nm[k] = v
		case strings.Contains(s, "#"):
			nm[k] = r.one(s, file, loc+"/mapping/"+k)
		case strings.ContainsAny(s, "/."):
			r.c.add(CodeRefUnsupported, "%s: %s (%s)", file, s, loc+"/mapping/"+k)
			nm[k] = v
		default:
			nm[k] = v
		}
	}
	out["mapping"] = nm
	return out
}
