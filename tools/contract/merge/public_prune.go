package merge

import "strings"

// CodePublicUnprunable is reported when the public view cannot be pruned safely, so nothing is published.
const CodePublicUnprunable = "E_PUBLIC_UNPRUNABLE"

const maxPruneDepth = 32

type pruner struct {
	doc map[string]any
	c   collector
}

// item removes internal operations from one path item (inlining a $ref first) and reports whether it still has an operation.
func (p *pruner) item(item map[string]any, depth int) bool {
	if depth > maxPruneDepth {
		p.c.add(CodePublicUnprunable, "callbacks nest deeper than %d levels", maxPruneDepth)
		return true
	}
	if _, ok := item["$ref"]; ok && !p.inline(item) {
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
		p.callbacks(op, depth+1)
		ops++
	}
	return ops > 0
}

// inline replaces a path item $ref chain by a copy of the components.pathItems entry it ends at, keeping the sibling fields.
func (p *pruner) inline(item map[string]any) bool {
	layers, seen := []map[string]any{item}, map[string]bool{}
	cur := item
	for {
		ref, _ := cur["$ref"].(string)
		ptr, local := strings.CutPrefix(ref, "#")
		if !local || !strings.HasPrefix(ptr, "/components/pathItems/") || seen[ref] {
			p.c.add(CodePublicUnprunable, "path item $ref %q is not an acyclic local components.pathItems reference", ref)
			return false
		}
		seen[ref] = true
		v, found := resolvePointer(p.doc, ptr)
		next, isMap := v.(map[string]any)
		if !found || !isMap {
			p.c.add(CodePublicUnprunable, "path item $ref %q does not resolve to a path item", ref)
			return false
		}
		layers = append(layers, next)
		if _, again := next["$ref"]; !again {
			break
		}
		cur = next
	}
	merged := map[string]any{}
	for i := len(layers) - 1; i >= 0; i-- {
		for k, v := range layers[i] {
			if k != "$ref" {
				merged[k] = deepCopy(v)
			}
		}
	}
	for k := range item {
		delete(item, k)
	}
	for k, v := range merged {
		item[k] = v
	}
	return true
}

func (p *pruner) callbacks(op map[string]any, depth int) {
	cbs, ok := op["callbacks"].(map[string]any)
	if !ok {
		return
	}
	for name, v := range cbs {
		if cb, isMap := v.(map[string]any); isMap && !p.callback(cb, depth) {
			delete(cbs, name)
		}
	}
	if len(cbs) == 0 {
		delete(op, "callbacks")
	}
}

// callback prunes every path item of a callback object and reports whether any is left.
func (p *pruner) callback(cb map[string]any, depth int) bool {
	if _, ok := cb["$ref"]; ok {
		return true
	}
	for expr, v := range cb {
		if item, isMap := v.(map[string]any); isMap && !p.item(item, depth) {
			delete(cb, expr)
		}
	}
	return len(cb) > 0
}

// components applies the same rule to reusable callbacks and path items. A component that empties stays, so references to it hold.
func (p *pruner) components(comps map[string]any) {
	cbs, _ := comps["callbacks"].(map[string]any)
	for _, v := range cbs {
		if cb, ok := v.(map[string]any); ok {
			p.callback(cb, 0)
		}
	}
	items, _ := comps["pathItems"].(map[string]any)
	for _, v := range items {
		if item, ok := v.(map[string]any); ok {
			p.item(item, 0)
		}
	}
}
