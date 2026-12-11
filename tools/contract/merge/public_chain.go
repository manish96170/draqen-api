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

// itemName is the one place a path item reference is turned into the name of its components.pathItems entry: percent-decoding and
// JSON pointer unescaping as resolvePointer does, one segment only. Every spelling of a target gives the same name, and the name is
// the key of the chain measurement, the cache and the build.
func itemName(ref string) (string, bool) {
	rest, ok := strings.CutPrefix(ref, "#/components/pathItems/")
	if !ok || strings.Contains(rest, "/") {
		return "", false
	}
	name, ok := unescape(rest)
	return name, ok && name != ""
}

// chainTooLong follows $ref links from the item called name without building anything and reports whether the chain has more than
// maxChain links. A link that cannot be named ends the walk; the build reports it.
func (p *pruner) chainTooLong(name string) bool {
	var ok bool
	for n := 1; n <= maxChain; n++ {
		p.steps++
		src, _ := p.items()[name].(map[string]any)
		next, isRef := src["$ref"].(string)
		if !isRef {
			return false
		}
		if name, ok = itemName(next); !ok {
			return false
		}
	}
	return true
}

func (p *pruner) items() map[string]any {
	comps, _ := p.doc["components"].(map[string]any)
	items, _ := comps["pathItems"].(map[string]any)
	return items
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
