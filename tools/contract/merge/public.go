package merge

import "strings"

// Public is the public view (RULE-5): operations with x-internal: true are dropped from paths, webhooks, callbacks (any depth)
// and reusable path items; emptied callbacks and path items go with them. A path item that is a $ref to components.pathItems is
// replaced by a pruned copy of its target (siblings of the $ref win), so an internal operation never survives through a reference
// and the shared target stays as it is for other users. A reference that cannot be followed fails closed with E_PUBLIC_UNPRUNABLE.
// Then every component no remaining operation reaches is dropped. Security schemes stay. The input is not changed.
func Public(doc map[string]any) (map[string]any, error) {
	out, _, err := public(doc)
	return out, err
}

// public is Public that also returns the number of reference steps taken, so tests can bound the work done.
func public(doc map[string]any) (map[string]any, int, error) {
	out, _ := deepCopy(doc).(map[string]any)
	p := newPruner(doc)
	for _, section := range []string{"paths", "webhooks"} {
		items, ok := out[section].(map[string]any)
		if !ok {
			continue
		}
		for name, v := range items {
			if section == "paths" && strings.HasPrefix(name, "x-") {
				continue
			}
			if item, isMap := v.(map[string]any); isMap && !p.item(item) {
				delete(items, name)
			}
		}
	}
	comps, _ := out["components"].(map[string]any)
	p.components(comps)
	checkSchemaKeywords(doc, &p.c)
	checkLocalURIs(doc, &p.c)
	if ps := p.c.list(); len(ps) > 0 {
		return nil, p.steps, ps
	}
	out["components"] = reachable(comps, out)
	return out, p.steps, nil
}

func deepCopy(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[k] = deepCopy(x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = deepCopy(x)
		}
		return out
	}
	return v
}

func reachable(comps map[string]any, doc map[string]any) map[string]any {
	keep := map[compKey]bool{}
	var queue []compKey
	visit := func(ref string) {
		kind, name, ok := componentKey(ref)
		if k := (compKey{kind, name}); ok && !keep[k] {
			keep[k] = true
			queue = append(queue, k)
		}
	}
	owners := operationOwners(comps)
	onID := func(id string) {
		for _, k := range owners[id] {
			visit("#/components/" + escape(k.kind) + "/" + escape(k.name))
		}
	}
	into := func(ref, _ string) { visit(ref) }
	walkEdges(doc["paths"], kPaths, into, onID)
	walkEdges(doc["webhooks"], kWebhooks, into, onID)
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		items, _ := comps[k.kind].(map[string]any)
		walkEdges(items[k.name], componentKind(k.kind), into, onID)
	}
	out := map[string]any{}
	for kind, v := range comps {
		items, _ := v.(map[string]any)
		sub := map[string]any{}
		for name, c := range items {
			if keep[compKey{kind, name}] || kind == "securitySchemes" {
				sub[name] = c
			}
		}
		if len(sub) > 0 {
			out[kind] = sub
		}
	}
	return out
}
