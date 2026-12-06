package merge

import "strings"

// Public is the public view (RULE-5): operations with x-internal: true are dropped from paths, webhooks, callbacks (any depth)
// and reusable path items; emptied callbacks and path items go with them. Then every component no remaining operation reaches
// is dropped. Security schemes stay. The input is not changed.
func Public(doc map[string]any) map[string]any {
	out, _ := deepCopy(doc).(map[string]any)
	for _, section := range []string{"paths", "webhooks"} {
		items, ok := out[section].(map[string]any)
		if !ok {
			continue
		}
		for name, v := range items {
			if item, isMap := v.(map[string]any); isMap && !pruneItem(item) {
				delete(items, name)
			}
		}
	}
	comps, _ := out["components"].(map[string]any)
	pruneComponents(comps)
	out["components"] = reachable(comps, out)
	return out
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

// pruneItem removes internal operations from one path item and reports whether it still has an operation (or is a $ref).
func pruneItem(item map[string]any) bool {
	if _, ok := item["$ref"]; ok {
		return true
	}
	ops := 0
	for _, k := range methodOrder {
		op, ok := item[k].(map[string]any)
		if !ok {
			continue
		}
		if op["x-internal"] == true {
			delete(item, k)
			continue
		}
		pruneCallbacks(op)
		ops++
	}
	return ops > 0
}

func pruneCallbacks(op map[string]any) {
	cbs, ok := op["callbacks"].(map[string]any)
	if !ok {
		return
	}
	for name, v := range cbs {
		if cb, isMap := v.(map[string]any); isMap && !pruneCallback(cb) {
			delete(cbs, name)
		}
	}
	if len(cbs) == 0 {
		delete(op, "callbacks")
	}
}

// pruneCallback prunes every path item of a callback object and reports whether any is left.
func pruneCallback(cb map[string]any) bool {
	if _, ok := cb["$ref"]; ok {
		return true
	}
	for expr, v := range cb {
		if item, isMap := v.(map[string]any); isMap && !pruneItem(item) {
			delete(cb, expr)
		}
	}
	return len(cb) > 0
}

// pruneComponents applies the same rule to reusable callbacks and path items. A component that empties stays, so references to it hold.
func pruneComponents(comps map[string]any) {
	cbs, _ := comps["callbacks"].(map[string]any)
	for _, v := range cbs {
		if cb, ok := v.(map[string]any); ok {
			pruneCallback(cb)
		}
	}
	items, _ := comps["pathItems"].(map[string]any)
	for _, v := range items {
		if item, ok := v.(map[string]any); ok {
			pruneItem(item)
		}
	}
}

func reachable(comps map[string]any, doc map[string]any) map[string]any {
	keep := map[string]bool{}
	var queue []string
	visit := func(ref string) {
		parts := strings.Split(strings.TrimPrefix(ref, "#/components/"), "/")
		if len(parts) < 2 || !strings.HasPrefix(ref, "#/components/") {
			return
		}
		if key := parts[0] + "/" + parts[1]; !keep[key] {
			keep[key] = true
			queue = append(queue, key)
		}
	}
	refsIn(doc["paths"], visit)
	refsIn(doc["webhooks"], visit)
	for len(queue) > 0 {
		kind, name, _ := strings.Cut(queue[0], "/")
		queue = queue[1:]
		items, _ := comps[kind].(map[string]any)
		refsIn(items[name], visit)
	}
	out := map[string]any{}
	for kind, v := range comps {
		items, _ := v.(map[string]any)
		sub := map[string]any{}
		for name, c := range items {
			if keep[kind+"/"+name] || kind == "securitySchemes" {
				sub[name] = c
			}
		}
		if len(sub) > 0 {
			out[kind] = sub
		}
	}
	return out
}
