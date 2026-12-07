package merge

import "strings"

// Validate checks that nothing in doc dangles: every $ref and every discriminator.mapping value resolves, every link names an
// operation that exists, and every local operationRef resolves. label prefixes the problems ("merged" or "public").
func Validate(doc map[string]any, label string) Problems {
	c := &collector{}
	ids := map[string]bool{}
	walk(doc, kRoot, "", func(k pos, m map[string]any, _ string) bool {
		if id, ok := m["operationId"].(string); ok && k == kOperation {
			ids[id] = true
		}
		return true
	})
	walkRefs(doc, kRoot, "", func(ref, loc string) {
		if !strings.HasPrefix(ref, "#/") || !pointerExists(doc, ref[1:]) {
			c.add(CodeRefDangling, "%s: %s (%s)", label, ref, loc)
		}
	})
	walk(doc, kRoot, "", func(k pos, link map[string]any, loc string) bool {
		if k != kLink {
			return true
		}
		if id, ok := link["operationId"].(string); ok && !ids[id] {
			c.add(CodeRefDangling, "%s: link operationId %s (%s)", label, id, loc)
		}
		if ref, ok := link["operationRef"].(string); ok && (!strings.HasPrefix(ref, "#/") || !pointerExists(doc, ref[1:])) {
			c.add(CodeRefDangling, "%s: link operationRef %s (%s)", label, ref, loc)
		}
		return true
	})
	return c.list()
}
