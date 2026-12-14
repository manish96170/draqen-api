package filter

func (p *parser) unary(sc qscope) *qnode {
	negs := 0
	for {
		t := p.peek()
		switch {
		case t.kind == tNeg && adj(t, p.toks[p.i+1]) && p.toks[p.i+1].kind != tEOF:
			negs++
			p.next()
			continue
		case t.kind == tNeg:
			p.next()
			p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.end, "a - must be attached to the term it negates", "token", "-"))
			continue
		case p.isKw(t, "NOT", "not") && !p.opAfter(p.i) && p.toks[p.i+1].start > t.end && !p.isEndAfter(p.i):
			negs++
			p.next()
			continue
		}
		break
	}
	n := p.primary(sc)
	if negs%2 == 1 {
		return p.negate.neg(n)
	}
	return n
}

func (p *parser) isEndAfter(i int) bool { k := p.toks[i+1].kind; return k == tEOF || k == tRParen }

func (p *parser) primary(sc qscope) *qnode {
	t := p.peek()
	if t.kind == tLParen {
		return p.group(sc)
	}
	if p.stop {
		p.i = len(p.toks) - 1
		return nil
	}
	if k := t.kind; k == tEOF || k == tRParen {
		return nil
	}
	return p.term(sc)
}

// group parses ( or_expr ). Nesting deeper than the limit skips the group with ql.too_deep.
func (p *parser) group(sc qscope) *qnode {
	open := p.next()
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
	n := p.parseOr(sc)
	return p.closeGroup(open, n)
}

func (p *parser) closeGroup(open token, n *qnode) *qnode {
	if p.peek().kind == tRParen {
		p.next()
	} else {
		p.diags = append(p.diags, qdiag(QLUnbalancedParen, open.start, open.end, "( is not closed").withHint("add a closing )"))
	}
	return n
}

// skipGroup consumes tokens up to and including the matching ) of open (already consumed) and reports a missing one.
func (p *parser) skipGroup(open token) {
	depth := 1
	for depth > 0 && p.peek().kind != tEOF {
		switch p.next().kind {
		case tLParen:
			depth++
		case tRParen:
			depth--
		}
	}
	if depth > 0 {
		p.diags = append(p.diags, qdiag(QLUnbalancedParen, open.start, open.end, "( is not closed").withHint("add a closing )"))
	}
}

// spaceBefore reports a missing separator before an implicit-AND term (F07 8.4.1: and_expr = unary { ( ws and_kw ws | ws1 ) unary }).
// ws is `{ " " | "\t" | "\n" }` and may be empty, so explicit or/and (symbols or keywords, which the lexer already delimits) need no
// space; only the implicit AND needs ws1. A preceding "(" or explicit operator is not an implicit join. OPEN: `(` directly after a
// word (`a(b)`) is read as an implicit AND without ws1.
func (p *parser) spaceBefore(t token) {
	if p.i == 0 {
		return
	}
	prev := p.toks[p.i-1]
	if prev.kind == tLParen || prev.kind == tOrSym || prev.kind == tAndSym || prev.kind == tNeg || p.isOr(p.i-1) || p.isAnd(p.i-1) {
		return
	}
	if prev.end == t.start {
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, t.start, t.start+1, "whitespace is required between terms", "token", t.s, "reason", "whitespace").withHint("put a space before "+t.s))
	}
}
