package merge

// compKey names one entry of components.
type compKey struct{ kind, name string }

// walkEdges calls onRef for every reference at a real position below v (each $ref, each discriminator.mapping value and each local
// link operationRef) and onID for the operationId of every link. A link names its target operation, so it keeps the component that
// holds that operation alive.
func walkEdges(v any, k pos, onRef func(ref, loc string), onID func(id string)) {
	walk(v, k, "", func(k pos, m map[string]any, loc string) bool {
		if s, ok := m["$ref"].(string); ok {
			onRef(s, loc)
		}
		switch k {
		case kDiscriminator:
			mappingRefs(m, func(r string) { onRef(r, loc) })
		case kLink:
			if s, ok := m["operationRef"].(string); ok {
				onRef(s, loc)
			}
			if s, ok := m["operationId"].(string); ok {
				onID(s)
			}
		}
		return true
	})
}

// operationOwners maps each operationId found in components.pathItems and components.callbacks to the components that hold it.
func operationOwners(comps map[string]any) map[string][]compKey {
	out := map[string][]compKey{}
	for _, kind := range []string{"pathItems", "callbacks"} {
		items, _ := comps[kind].(map[string]any)
		for _, name := range sortedKeys(items) {
			walk(items[name], componentKind(kind), "", func(k pos, m map[string]any, _ string) bool {
				if id, ok := m["operationId"].(string); ok && k == kOperation {
					out[id] = append(out[id], compKey{kind, name})
				}
				return true
			})
		}
	}
	return out
}

// unsupportedKeywords are the schema keywords that name a target by anchor or by dynamic scope. The contract does not use them, and
// reachability cannot follow them, so a schema that carries one is rejected instead of being published with a dangling target.
var unsupportedKeywords = []string{"$dynamicRef", "$recursiveRef", "$dynamicAnchor", "$recursiveAnchor", "$anchor"}

func checkSchemaKeywords(doc map[string]any, c *collector) {
	walk(doc, kRoot, "", func(k pos, m map[string]any, loc string) bool {
		if k == kSchema {
			for _, kw := range unsupportedKeywords {
				if _, has := m[kw]; has {
					c.add(CodeRefUnsupported, "%s at %s is not supported; reference the schema with $ref to components.schemas", kw, loc)
				}
			}
		}
		return true
	})
}
