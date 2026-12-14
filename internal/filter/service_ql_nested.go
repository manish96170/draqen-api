package filter

// nestedGroup parses f:( ... ) and f.some|every|none:( ... ): the inner terms use the registry of the related entity.
func (p *parser) nestedGroup(sc qscope, t token, fd Field, mod string) *qnode {
	open := p.next()
	sub, ok := sc.nested(fd.Nested)
	switch {
	case !ok:
		p.diags = append(p.diags, qdiag(QLBadOperatorForType, t.start, open.end, fd.Key+" has no nested filter", "field", fd.Key))
	case mod == "every" && !has(fd.Ops, "every"):
		p.diags = append(p.diags, qdiag(QLEveryNotAllowed, t.start, open.end, "every is not allowed on "+fd.Key, "field", fd.Key).withHint("use and with several terms"))
	case mod != "" && !quantifiers[mod]:
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, open.end, "."+mod+" does not take a group", "token", mod))
	case mod != "" && !has(fd.Ops, mod):
		p.diags = append(p.diags, qdiag(QLBadOperatorForType, t.start, open.end, "."+mod+" is not available for "+fd.Key, "field", fd.Key).withHint(opsHint(fd)))
	default:
		return p.nestedBody(sub, open, fd, mod)
	}
	p.skipGroup(open)
	return nil
}

func (p *parser) nestedBody(sub qscope, open token, fd Field, mod string) *qnode {
	if p.depth+1 > MaxQueryNesting {
		p.diags = append(p.diags, qdiag(QLTooDeep, open.start, open.end, "groups are nested deeper than 6 levels", "max", "6"))
		p.skipGroup(open)
		return nil
	}
	p.depth++
	defer func() { p.depth-- }()
	if p.peek().kind == tRParen {
		cl := p.next()
		p.diags = append(p.diags, qdiag(QLEmptyGroup, open.start, cl.end, "empty group").withHint("put a term between ( and )"))
		return nil
	}
	inner := p.closeGroup(open, p.parseOr(sub))
	if inner == nil {
		return nil
	}
	return &qnode{kind: kNest, key: fd.Key, quant: mod, card: fd.Cardinality, kids: []*qnode{inner}, start: open.start, end: inner.end}
}
