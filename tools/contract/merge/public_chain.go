package merge

import "strings"

// dropInternalItem removes every operation of a path item that is itself marked x-internal: true.
func dropInternalItem(item map[string]any) {
	if item["x-internal"] == true {
		for _, k := range methodOrder {
			delete(item, k)
		}
	}
}

// chainTooLong follows $ref links from ref without building anything and reports whether the chain has more than maxChain links.
func (p *pruner) chainTooLong(ref string) bool {
	for n := 1; n <= maxChain; n++ {
		const prefix = "#/components/pathItems/"
		name, ok := strings.CutPrefix(ref, prefix)
		if !ok || strings.ContainsAny(name, "~/%") {
			return false
		}
		src, _ := p.items()[name].(map[string]any)
		next, isRef := src["$ref"].(string)
		if !isRef {
			return false
		}
		ref = next
	}
	return true
}

func (p *pruner) items() map[string]any {
	comps, _ := p.doc["components"].(map[string]any)
	items, _ := comps["pathItems"].(map[string]any)
	return items
}
