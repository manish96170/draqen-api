package merge

import "strings"

// Public is the public view (RULE-5): operations with x-internal: true are dropped from paths, webhooks, callbacks (any depth)
// and reusable path items; emptied callbacks and path items go with them. A path item that is a $ref to components.pathItems is
// replaced by a pruned copy of its target (siblings of the $ref win), so an internal operation never survives through a reference
// and the shared target stays as it is for other users. A reference that cannot be followed fails closed with E_PUBLIC_UNPRUNABLE.
// Then every component no remaining operation reaches is dropped. Security schemes stay. The input is not changed.
func Public(doc map[string]any) (map[string]any, error) {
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
	if ps := p.c.list(); len(ps) > 0 {
		return nil, ps
	}
	out["components"] = reachable(comps, out)
	return out, nil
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
	type key struct{ kind, name string }
	keep := map[key]bool{}
	var queue []key
	visit := func(ref string) {
		kind, name, ok := componentKey(ref)
		if k := (key{kind, name}); ok && !keep[k] {
			keep[k] = true
			queue = append(queue, k)
		}
	}
	into := func(ref, _ string) { visit(ref) }
	walkRefs(doc["paths"], kPaths, "", into)
	walkRefs(doc["webhooks"], kWebhooks, "", into)
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		items, _ := comps[k.kind].(map[string]any)
		walkRefs(items[k.name], componentKind(k.kind), "", into)
	}
	out := map[string]any{}
	for kind, v := range comps {
		items, _ := v.(map[string]any)
		sub := map[string]any{}
		for name, c := range items {
			if keep[key{kind, name}] || kind == "securitySchemes" {
				sub[name] = c
			}
		}
		if len(sub) > 0 {
			out[kind] = sub
		}
	}
	return out
}
