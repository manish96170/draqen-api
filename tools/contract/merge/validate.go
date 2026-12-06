package merge

import "strings"

// Validate checks that nothing in doc dangles: every $ref and every discriminator.mapping value resolves, every link names an
// operation that exists, and every local operationRef resolves. label prefixes the problems ("merged" or "public").
func Validate(doc map[string]any, label string) Problems {
	c := &collector{}
	ids := map[string]bool{}
	collectIDs(doc, ids)
	walkRefs(doc, "", func(ref, loc string) {
		if !strings.HasPrefix(ref, "#/") || !pointerExists(doc, ref[1:]) {
			c.add(CodeRefDangling, "%s: %s (%s)", label, ref, loc)
		}
	})
	walkLinks(doc, "", func(link map[string]any, loc string) {
		if id, ok := link["operationId"].(string); ok && !ids[id] {
			c.add(CodeRefDangling, "%s: link operationId %s (%s)", label, id, loc)
		}
		if ref, ok := link["operationRef"].(string); ok && (!strings.HasPrefix(ref, "#/") || !pointerExists(doc, ref[1:])) {
			c.add(CodeRefDangling, "%s: link operationRef %s (%s)", label, ref, loc)
		}
	})
	return c.list()
}

func collectIDs(v any, ids map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		if id, ok := t["operationId"].(string); ok {
			ids[id] = true
		}
		for k, x := range t {
			if k != "links" {
				collectIDs(x, ids)
			}
		}
	case []any:
		for _, x := range t {
			collectIDs(x, ids)
		}
	}
}

// walkRefs calls f for every reference below v with its location; bare discriminator names are reported as component schemas.
func walkRefs(v any, loc string, f func(ref, loc string)) {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(t) {
			x := t[k]
			if s, ok := x.(string); ok && k == "$ref" {
				f(s, loc)
				continue
			}
			if k == "discriminator" {
				mappingRefs(x, func(r string) { f(r, loc+"/discriminator") })
			}
			walkRefs(x, loc+"/"+k, f)
		}
	case []any:
		for _, x := range t {
			walkRefs(x, loc, f)
		}
	}
}

func walkLinks(v any, loc string, f func(link map[string]any, loc string)) {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(t) {
			if links, ok := t[k].(map[string]any); ok && k == "links" {
				for _, name := range sortedKeys(links) {
					if l, isMap := links[name].(map[string]any); isMap {
						f(l, loc+"/links/"+name)
					}
				}
			}
			walkLinks(t[k], loc+"/"+k, f)
		}
	case []any:
		for _, x := range t {
			walkLinks(x, loc, f)
		}
	}
}
