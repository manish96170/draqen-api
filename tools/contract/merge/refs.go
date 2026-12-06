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

// target splits a reference into the fragment it names (file when it has no file part) and a JSON pointer with at least one segment.
func (r refs) target(ref, file string) (tfile, ptr string, ok bool) {
	t, ptr, found := strings.Cut(ref, "#")
	if t != "" {
		t = path.Clean(t)
	}
	if !found || len(pointerSegments(ptr)) < 1 || ptr[0] != '/' || (t != "" && !fileRef.MatchString(t)) {
		return "", "", false
	}
	if t == "" {
		t = file
	}
	return t, ptr, true
}

// one rewrites a reference to a local pointer of the merged document. Any pointer that resolves in the named fragment is accepted;
// a local pointer outside components, such as #/paths/~1x/get/responses/404, may also name another fragment's content. Whether the
// target survives in the merged and the public file is checked by Validate.
func (r refs) one(ref, file, loc string) string {
	t, ptr, ok := r.target(ref, file)
	if !ok {
		r.c.add(CodeRefUnsupported, "%s: %s (%s)", file, ref, loc)
		return ref
	}
	f, found := r.frags[t]
	if found && t == file && !strings.HasPrefix(ptr, "/components/") && !pointerExists(f.Doc, ptr) {
		return "#" + ptr // a local pointer outside components may name another fragment's path; Validate checks the merged document
	}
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
			cur, seen := "#/components/"+escape(kind)+"/"+escape(name), map[string]bool{}
			for {
				if seen[cur] {
					c.add(CodeRefCycle, "%s", "#/components/"+escape(kind)+"/"+escape(name))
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
	kind, name, ok := componentKey(ref)
	if !ok {
		return "", false
	}
	items, _ := comps[kind].(map[string]any)
	m, _ := items[name].(map[string]any)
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
