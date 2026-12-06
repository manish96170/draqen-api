package merge

import "strings"

// indexRef resolves a path item $ref chain into components.pathItems, with a cycle guard, and indexes the operations of the item it
// ends at, so the operationId and tag checks run on them. The path keeps the $ref.
func (m *merger) indexRef(s *section, f Fragment, p string, raw map[string]any) {
	cur, file, seen := raw, f.File, map[string]bool{}
	for cur["$ref"] != nil {
		ref, _ := cur["$ref"].(string)
		tf, ptr, ok := m.refs.target(ref, file)
		if !ok || seen[tf+"#"+ptr] {
			if ok {
				m.c.add(CodeRefCycle, "%s: %s", file, ref)
			}
			return
		}
		seen[tf+"#"+ptr] = true
		if !strings.HasPrefix(ptr, "/components/pathItems/") {
			m.c.add(CodeRefUnsupported, "%s: %s (a path item $ref must name components.pathItems)", file, ref)
			return
		}
		v, found := resolvePointer(m.refs.frags[tf].Doc, ptr)
		next, isMap := v.(map[string]any)
		if !found || !isMap {
			return
		}
		cur, file = next, tf
	}
	resolved, _ := m.refs.rewrite(cur, file, "/components/pathItems").(map[string]any)
	for _, k := range sortedKeys(resolved) {
		if isMethod(k) {
			m.index(s, f, p, k, resolved[k], resolved["parameters"])
		}
	}
}
