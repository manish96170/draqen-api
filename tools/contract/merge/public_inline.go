package merge

import "strings"

// target is the pruned form of one components.pathItems entry, built once and shared by every reference to it. It is read only after
// it is built. size counts the nodes its expansion has in the output, which is what the budget limits.
type target struct {
	m     map[string]any
	raw   map[string]bool // operations present before pruning
	size  int
	chain int
	deep  int
}

// inlineRef replaces a path item that is a $ref by the pruned target plus its own (pruned) sibling fields. Anything that cannot be
// followed safely is a problem and nothing is published.
func (p *pruner) inlineRef(item map[string]any, ref any) bool {
	r, _ := ref.(string)
	t := p.resolve(r)
	if t == nil {
		return true
	}
	own := make(map[string]any, len(item))
	for k, v := range item {
		if k != "$ref" {
			own[k] = v
		}
	}
	for _, k := range methodOrder {
		if _, clash := own[k]; clash && t.raw[k] {
			p.c.add(CodePublicUnprunable, "path item $ref %q and the item itself both define %s", r, k)
			return true
		}
	}
	p.ops(own)
	for k := range item {
		delete(item, k)
	}
	for k, v := range t.m {
		item[k] = v
	}
	for k, v := range own {
		item[k] = v
	}
	p.use(t)
	for _, k := range methodOrder {
		if _, ok := item[k]; ok {
			return true
		}
	}
	return false
}

// use charges one more expansion of t to the budget.
func (p *pruner) use(t *target) {
	if p.acc += t.size; p.acc > p.limit {
		p.c.add(CodePublicUnprunable, "the public view would expand to more than %d nodes through path item references", p.limit)
		p.acc = 0
	}
	p.deep = max(p.deep, t.deep+1)
}

func (p *pruner) resolve(ref string) *target {
	if t, ok := p.cache[ref]; ok {
		return t
	}
	ptr, local := strings.CutPrefix(ref, "#")
	if !local || !strings.HasPrefix(ptr, "/components/pathItems/") {
		p.c.add(CodePublicUnprunable, "path item $ref %q is not a local components.pathItems reference", ref)
		return nil
	}
	if p.building[ref] {
		p.c.add(CodePublicUnprunable, "path item references are recursive")
		return nil
	}
	v, found := resolvePointer(p.doc, ptr)
	src, isMap := v.(map[string]any)
	if !found || !isMap {
		p.c.add(CodePublicUnprunable, "path item $ref %q does not resolve to a path item", ref)
		return nil
	}
	p.building[ref] = true
	defer delete(p.building, ref)
	acc, deep := p.acc, p.deep
	p.acc, p.deep = 0, 0
	t := p.build(deepCopy(src).(map[string]any), countNodes(src))
	p.acc, p.deep = acc, deep
	if t != nil {
		p.cache[ref] = t
	}
	return t
}

func (p *pruner) build(own map[string]any, nodes int) *target {
	t := &target{m: map[string]any{}, raw: map[string]bool{}, chain: 1}
	if ref, ok := own["$ref"]; ok {
		base := p.resolve(asString(ref))
		if base == nil {
			return nil
		}
		if t.chain = base.chain + 1; t.chain > maxChain {
			p.c.add(CodePublicUnprunable, "path item reference chain is longer than %d", maxChain)
			return nil
		}
		for k := range base.raw {
			t.raw[k] = true
		}
		for _, k := range methodOrder {
			if _, clash := own[k]; clash && base.raw[k] {
				p.c.add(CodePublicUnprunable, "path item $ref %q and the item itself both define %s", asString(ref), k)
				return nil
			}
		}
		for k, v := range base.m {
			t.m[k] = v
		}
		p.use(base)
		delete(own, "$ref")
	}
	for _, k := range methodOrder {
		if _, ok := own[k]; ok {
			t.raw[k] = true
		}
	}
	p.ops(own)
	for k, v := range own {
		t.m[k] = v
	}
	if p.deep > maxPruneDepth {
		p.c.add(CodePublicUnprunable, "callbacks nest deeper than %d levels through references", maxPruneDepth)
		return nil
	}
	t.size, t.deep = nodes+p.acc, p.deep
	return t
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}
