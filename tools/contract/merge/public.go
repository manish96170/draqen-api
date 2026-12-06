package merge

import "strings"

// Public is the public view (RULE-5): operations with x-internal: true are dropped, then every component not reachable from the
// remaining paths is dropped. Security schemes stay. The input is not changed.
func Public(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc))
	for k, v := range doc {
		out[k] = v
	}
	paths := map[string]any{}
	src, _ := doc["paths"].(map[string]any)
	for p, v := range src {
		item, _ := v.(map[string]any)
		kept, ops := map[string]any{}, 0
		for k, x := range item {
			if op, isOp := x.(map[string]any); isMethod(k) && isOp && op["x-internal"] == true {
				continue
			}
			if isMethod(k) {
				ops++
			}
			kept[k] = x
		}
		if ops > 0 {
			paths[p] = kept
		}
	}
	out["paths"] = paths
	comps, _ := doc["components"].(map[string]any)
	out["components"] = reachable(comps, out)
	return out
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
	collect(doc["paths"], visit)
	collect(doc["webhooks"], visit)
	for len(queue) > 0 {
		kind, name, _ := strings.Cut(queue[0], "/")
		queue = queue[1:]
		items, _ := comps[kind].(map[string]any)
		collect(items[name], visit)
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
