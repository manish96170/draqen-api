package filter

type qval struct {
	s          string
	start, end int
}

// valueList reads value {"," value}; every value must be attached to the operator or comma before it.
func (p *parser) valueList(op token) []qval {
	var out []qval
	prev := op
	for {
		t := p.peek()
		if (t.kind != tWord && t.kind != tPhrase) || !adj(prev, t) {
			p.diags = append(p.diags, qdiag(QLUnexpectedToken, prev.start, prev.end, "a value is expected after "+prev.s, "token", prev.s).withHint("write the value right after "+prev.s))
			return out
		}
		p.next()
		s := t.s
		if t.kind == tPhrase {
			s = t.val
		}
		out = append(out, qval{s, t.start, t.end})
		if c := p.peek(); c.kind == tComma && adj(t, c) {
			prev = p.next()
			continue
		}
		return out
	}
}

// skipValues recovers after a bad field: it drops the attached values or the group that follow the operator.
func (p *parser) skipValues(op token) {
	if nx := p.peek(); nx.kind == tLParen && adj(op, nx) {
		p.skipGroup(p.next())
		return
	}
	prev := op
	for {
		t := p.peek()
		if (t.kind != tWord && t.kind != tPhrase) || !adj(prev, t) {
			return
		}
		p.next()
		if c := p.peek(); c.kind == tComma && adj(t, c) {
			prev = p.next()
			continue
		}
		return
	}
}
