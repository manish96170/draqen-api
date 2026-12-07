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

// checkOverrides applies the same rule to the merged document, so the full merge and the public view agree. It looks only at real
// path item positions (paths, webhooks, components.pathItems, and the callbacks of components and of operations that stay public),
// never at examples or other payload. Like the public view it does not look inside a path item or operation that is internal, which
// is pruned anyway. Every path item that is a $ref to components.pathItems with a sibling x-internal: false must lead only to items
// and operations that are not internal.
func checkOverrides(doc map[string]any, c *collector) {
	comps, _ := doc["components"].(map[string]any)
	items, _ := comps["pathItems"].(map[string]any)
	w := overrideWalk{items: items, c: c}
	for _, section := range []any{doc["paths"], doc["webhooks"], comps["pathItems"]} {
		m, _ := section.(map[string]any)
		for _, v := range m {
			w.item(v)
		}
	}
	cbs, _ := comps["callbacks"].(map[string]any)
	for _, v := range cbs {
		w.callback(v)
	}
}

type overrideWalk struct {
	items map[string]any
	c     *collector
}

func (w overrideWalk) item(v any) {
	item, _ := v.(map[string]any)
	if ref, ok := item["$ref"].(string); ok && item["x-internal"] == false && chainInternal(w.items, ref) {
		w.c.add(CodeInternalOverride, "x-internal: false next to $ref %q would show an internal path item or operation", ref)
	}
	if item["x-internal"] == true {
		return
	}
	for _, k := range methodOrder {
		op, _ := item[k].(map[string]any)
		if op == nil || op["x-internal"] == true {
			continue
		}
		cbs, _ := op["callbacks"].(map[string]any)
		for _, cb := range cbs {
			w.callback(cb)
		}
	}
}

// callback visits the path items of one callback object (a reference to components.callbacks is visited there).
func (w overrideWalk) callback(v any) {
	cb, _ := v.(map[string]any)
	for expr, item := range cb {
		if expr != "$ref" {
			w.item(item)
		}
	}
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
