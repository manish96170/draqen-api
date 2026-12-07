package merge

// target is the pruned form of one components.pathItems entry, built once and shared by every reference to it. It is read only after
// it is built. size counts the nodes its expansion has in the output, which is what the budget limits.
type target struct {
	m     map[string]any
	raw   map[string]bool // operations present before pruning
	size  int
	deep  int
	chain int // references from this target to the end of its chain, itself included
}

// inlineRef replaces a path item that is a $ref by the pruned target plus its own (pruned) sibling fields. Anything that cannot be
// followed safely is a problem and nothing is published.
func (p *pruner) inlineRef(item map[string]any, ref any) bool {
	r, _ := ref.(string)
	t := p.resolve(r, 1)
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
	p.use(t, 1)
	dropInternalItem(item)
	for _, k := range methodOrder {
		if _, ok := item[k]; ok {
			return true
		}
	}
	return false
}

// use charges one more expansion of t to the budget; level is 1 when t is reached through a callback and 0 through a $ref chain.
func (p *pruner) use(t *target, level int) {
	if p.acc += t.size; p.acc > p.limit {
		p.c.add(CodePublicUnprunable, "the public view would expand to more than %d nodes through path item references", p.limit)
		p.acc = 0
	}
	p.deep = max(p.deep, t.deep+level)
}

// resolve returns the pruned target of ref. depth counts the references already followed in the chain that led here, and is checked
// before anything is built, so a long chain is rejected after at most maxChain steps. A failure that depends only on the target is
// remembered; one caused by the depth of this particular chain is not, because the target may be fine as the start of a chain.
func (p *pruner) resolve(ref string, depth int) *target {
	name, named := itemName(ref)
	if !named {
		p.c.add(CodePublicUnprunable, "path item $ref %q is not a local components.pathItems reference", ref)
		return nil
	}
	if t, ok := p.cache[name]; ok {
		if depth+t.chain-1 > maxChain {
			p.c.add(CodePublicUnprunable, "a path item reference chain is longer than %d", maxChain)
			p.depthHit = true
			return nil
		}
		return t
	}
	if p.failed[name] {
		return nil
	}
	if depth == 1 && p.chainTooLong(name) {
		p.c.add(CodePublicUnprunable, "a path item reference chain is longer than %d", maxChain)
		p.failed[name] = true
		return nil
	}
	if depth > maxChain {
		p.c.add(CodePublicUnprunable, "a path item reference chain is longer than %d", maxChain)
		p.depthHit = true
		return nil
	}
	if len(p.building) >= maxBuilding {
		p.c.add(CodePublicUnprunable, "path item references nest more than %d levels", maxBuilding)
		p.depthHit = true
		return nil
	}
	if p.building[name] {
		p.c.add(CodePublicUnprunable, "path item references are recursive")
		return nil
	}
	src, isMap := p.items()[name].(map[string]any)
	if !isMap {
		p.c.add(CodePublicUnprunable, "path item $ref %q does not resolve to a path item", ref)
		p.failed[name] = true
		return nil
	}
	p.building[name] = true
	defer delete(p.building, name)
	acc, deep, hit := p.acc, p.deep, p.depthHit
	p.acc, p.deep, p.depthHit = 0, 0, false
	t := p.build(deepCopy(src).(map[string]any), countNodes(src), depth)
	if t != nil {
		p.cache[name] = t
	} else if !p.depthHit {
		p.failed[name] = true
	}
	p.acc, p.deep, p.depthHit = acc, deep, hit || p.depthHit
	return t
}

func (p *pruner) build(own map[string]any, nodes, depth int) *target {
	t := &target{m: map[string]any{}, raw: map[string]bool{}, chain: 1}
	if ref, ok := own["$ref"]; ok {
		base := p.resolve(asString(ref), depth+1)
		if base == nil {
			return nil
		}
		t.chain = base.chain + 1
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
		p.use(base, 0)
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
	dropInternalItem(t.m)
	if p.deep > maxPruneDepth {
		p.c.add(CodePublicUnprunable, "callbacks nest deeper than %d levels through references", maxPruneDepth)
		return nil
	}
	t.size, t.deep = nodes+p.acc, p.deep
	return t
}
