package merge

import "strings"

// CodeInternalOverride is reported when an x-internal: false next to a $ref would show a path item or operation that is internal.
const CodeInternalOverride = "E_INTERNAL_OVERRIDE"

// hasInternal reports whether a path item, or one of its operations, is marked x-internal: true.
func hasInternal(item map[string]any) bool {
	if item["x-internal"] == true {
		return true
	}
	for _, k := range methodOrder {
		if op, ok := item[k].(map[string]any); ok && op["x-internal"] == true {
			return true
		}
	}
	return false
}

// conflict reports (and records) a path item that defines an operation its target already has, or that tries to show an internal
// target with x-internal: false. A sibling x-internal can only hide.
func (p *pruner) conflict(ref string, own map[string]any, t *target) bool {
	for _, k := range methodOrder {
		if _, clash := own[k]; clash && t.raw[k] {
			p.c.add(CodePublicUnprunable, "path item $ref %q and the item itself both define %s", ref, k)
			return true
		}
	}
	if own["x-internal"] == false && t.internal {
		p.c.add(CodeInternalOverride, "x-internal: false next to $ref %q would show an internal path item or operation", ref)
		return true
	}
	if own["x-internal"] == false {
		delete(own, "x-internal") // a false that hides nothing is dropped, so the output equals the one without it
	}
	return false
}

// checkOverrides applies the same rule to the merged document, so the full merge and the public view agree. It walks the real
// positions of the document (never examples or other payload) and, like the public view, does not look inside a path item or
// operation that is internal, which is pruned anyway. Every path item that is a $ref to components.pathItems with a sibling
// x-internal: false must lead only to items and operations that are not internal.
func checkOverrides(doc map[string]any, c *collector) {
	comps, _ := doc["components"].(map[string]any)
	items, _ := comps["pathItems"].(map[string]any)
	walk(doc, kRoot, "", func(k pos, m map[string]any, _ string) bool {
		if ref, ok := m["$ref"].(string); ok && k == kPathItem && m["x-internal"] == false && chainInternal(items, ref) {
			c.add(CodeInternalOverride, "x-internal: false next to $ref %q would show an internal path item or operation", ref)
		}
		return (k != kPathItem && k != kOperation) || m["x-internal"] != true
	})
}

// chainInternal follows a path item reference chain and reports whether any item in it, or any of their operations, is internal.
func chainInternal(items map[string]any, ref string) bool {
	for range maxChain + 1 {
		name, ok := itemName(ref)
		if !ok || !strings.HasPrefix(ref, "#/") {
			return false
		}
		item, _ := items[name].(map[string]any)
		if hasInternal(item) {
			return true
		}
		if ref, ok = item["$ref"].(string); !ok {
			return false
		}
	}
	return false
}
