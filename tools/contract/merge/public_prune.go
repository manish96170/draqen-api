package merge

// CodePublicUnprunable is reported when the public view cannot be pruned safely, so nothing is published.
const CodePublicUnprunable = "E_PUBLIC_UNPRUNABLE"

// Limits of the public view: references in a chain, callback nesting through references, and the nodes the public document may
// expand to (a multiple of the input, with a hard cap).
const (
	maxChain       = 32
	maxBuilding    = 2000
	maxPruneDepth  = 32
	expandFactor   = 50
	maxExpandNodes = 2_000_000
)

type pruner struct {
	doc      map[string]any
	c        collector
	cache    map[string]*target
	building map[string]bool
	acc      int // nodes added by inlined references since the enclosing build started
	deep     int // deepest callback nesting through references since the enclosing build started
	limit    int
	failed   map[string]bool
	depthHit bool
	steps    int // reference links followed or resolved so far, read by tests to bound the work
}

func newPruner(doc map[string]any) *pruner {
	limit := min(expandFactor*countNodes(doc), maxExpandNodes)
	return &pruner{doc: doc, cache: map[string]*target{}, building: map[string]bool{}, failed: map[string]bool{}, limit: limit}
}

// item removes internal operations from one path item (inlining a $ref first) and reports whether it still has an operation.
func (p *pruner) item(item map[string]any) bool {
	if ref, ok := item["$ref"]; ok {
		return p.inlineRef(item, ref)
	}
	return p.ops(item) > 0
}

// ops drops the internal operations of a path item, prunes the callbacks of the others and counts what is left.
func (p *pruner) ops(item map[string]any) int {
	n := 0
	if v, has := item["x-internal"]; has {
		b, isBool := v.(bool)
		if !isBool {
			p.c.add(CodeInternalNotBool, "x-internal of a path item must be true or false, got %v", v)
			return 1
		}
		if b {
			dropInternalItem(item)
			return 0
		}
	}
	for _, k := range methodOrder {
		op, ok := item[k].(map[string]any)
		if !ok {
			continue
		}
		if v, has := op["x-internal"]; has {
			b, isBool := v.(bool)
			if !isBool {
				p.c.add(CodeInternalNotBool, "x-internal of %s must be true or false, got %v", k, v)
				return n + 1
			}
			if b {
				delete(item, k)
				continue
			}
		}
		p.callbacks(op)
		n++
	}
	return n
}

func (p *pruner) callbacks(op map[string]any) {
	cbs, ok := op["callbacks"].(map[string]any)
	if !ok {
		return
	}
	for name, v := range cbs {
		if cb, isMap := v.(map[string]any); isMap && !p.callback(cb) {
			delete(cbs, name)
		}
	}
	if len(cbs) == 0 {
		delete(op, "callbacks")
	}
}

// callback prunes every path item of a callback object (extensions are payload and stay as they are) and reports whether any is
// left. A callback that is a $ref stays, and its path items next to the $ref are pruned like any other.
func (p *pruner) callback(cb map[string]any) bool {
	for _, expr := range callbackItems(cb) {
		if item, isMap := cb[expr].(map[string]any); isMap && !p.item(item) {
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
			p.callback(cb)
		}
	}
	items, _ := comps["pathItems"].(map[string]any)
	for _, v := range items {
		if item, ok := v.(map[string]any); ok {
			p.item(item)
		}
	}
}

func countNodes(v any) int {
	n := 1
	switch t := v.(type) {
	case map[string]any:
		for _, x := range t {
			n += 1 + countNodes(x)
		}
	case []any:
		for _, x := range t {
			n += countNodes(x)
		}
	}
	return n
}
