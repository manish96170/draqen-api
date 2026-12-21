package filter

import "strings"

// verbatimTerm reads f.eq:v, f.neq:v, f.in:a,b, f.nin:a,b and the empty lists f.in:() and f.nin:(): the comparator of the key itself, with
// no sugar applied to the values (F07 8.4.5a).
func (p *parser) verbatimTerm(t, op token, fd Field, path, mod string) *qnode {
	tf := target(fd, path)
	if op.s != ":" || !has(tf.Ops, mod) {
		p.badOp(t, op, tf)
		p.skipValues(op)
		return nil
	}
	val, end, ok := p.verbatimValue(tf, op, mod)
	if !ok {
		return nil
	}
	return &qnode{kind: kLeaf, key: fd.Key, path: path, op: mod, val: val, card: fd.Cardinality, ops: tf.Ops, start: t.start, end: end}
}

func (p *parser) verbatimValue(tf Field, op token, mod string) (any, int, bool) {
	list := mod == "in" || mod == "nin"
	if nx := p.peek(); list && nx.kind == tLParen && adj(op, nx) {
		open := p.next()
		if cl := p.peek(); cl.kind == tRParen {
			p.next()
			return []any{}, cl.end, true
		}
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, open.start, open.end, "only () is a group after ."+mod, "token", "(").withHint("write a,b for values or () for none"))
		p.skipGroup(open)
		return nil, 0, false
	}
	vals := p.valueList(op)
	if len(vals) == 0 {
		return nil, 0, false
	}
	if !list && len(vals) != 1 {
		p.diags = append(p.diags, qdiag(QLBadOperatorForType, vals[1].start, vals[len(vals)-1].end, "."+mod+" takes one value", "operator", mod).withHint("use .in or .nin for a list"))
		return nil, 0, false
	}
	out := make([]any, 0, len(vals))
	for _, v := range vals {
		x, ok := p.value(tf, v)
		if !ok {
			return nil, 0, false
		}
		out = append(out, x)
	}
	if list {
		return out, vals[len(vals)-1].end, true
	}
	return out[0], vals[0].end, true
}

// withGroup parses f.with:( member { ws1 member } ): several members of one key object. A member is a verbatim comparator (.eq:v .neq:v
// .in:a,b .nin:a,b .null:true), a quantifier (.some:( ... ) .none:( ... ) .every:( ... )) or a term on a field of the related entity.
func (p *parser) withGroup(sc qscope, t token, fd Field) *qnode {
	open := p.next()
	sub, _ := sc.nested(fd.Nested)
	switch {
	case p.depth+1 > MaxQueryNesting:
		p.diags = append(p.diags, qdiag(QLTooDeep, open.start, open.end, "groups are nested deeper than 6 levels", "max", "6"))
	default:
		return p.withBody(sc, sub, open, fd)
	}
	p.skipGroup(open)
	return nil
}

func (p *parser) withBody(sc, sub qscope, open token, fd Field) *qnode {
	p.depth++
	defer func() { p.depth-- }()
	if cl := p.peek(); cl.kind == tRParen {
		p.next()
		p.diags = append(p.diags, qdiag(QLEmptyGroup, open.start, cl.end, "with needs at least one member").withHint("write one or more members, or use "+fd.Key+":() for no constraint"))
		return nil
	}
	n := &qnode{kind: kWith, key: fd.Key, card: fd.Cardinality, start: open.start}
	seen := map[string]bool{}
	var rest []*qnode
	for k := p.peek().kind; k != tRParen && k != tEOF && !p.stop; k = p.peek().kind {
		before := p.i
		p.spaceBefore(p.peek())
		if w := p.peek(); w.kind == tWord && strings.HasPrefix(w.s, ".") && p.toks[p.i+1].kind == tOp && adj(w, p.toks[p.i+1]) {
			if m := p.dotMember(sc, fd, seen); m != nil {
				n.kids = append(n.kids, m)
			}
		} else if sub.fields == nil {
			p.diags = append(p.diags, qdiag(QLBadOperatorForType, w.start, w.end, fd.Key+" has no nested filter", "field", fd.Key))
			p.next()
		} else if m := p.unary(sub); m != nil {
			rest = append(rest, m)
		}
		if p.i == before {
			p.next()
		}
	}
	n.rest = mkList(kAnd, rest)
	n.end = p.peek().end
	return p.closeGroup(open, n)
}

func (p *parser) dotMember(sc qscope, fd Field, seen map[string]bool) *qnode {
	w, op := p.next(), p.next()
	name := strings.ToLower(w.s[1:])
	if p.tooMany(w) {
		return nil
	}
	if seen[name] {
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, w.start, op.end, "member ."+name+" is written twice", "token", w.s))
		p.skipValues(op)
		return nil
	}
	seen[name] = true
	switch {
	case name == "null":
		return p.nullMember(w, op, fd)
	case verbatim[name]:
		return p.verbatimTerm(w, op, fd, "", name)
	case comparatorOps[w.s[1:]]:
		return p.verbatimTerm(w, op, fd, "", w.s[1:])
	case quantifiers[name] && fd.Nested != "":
		if nx := p.peek(); op.s == ":" && nx.kind == tLParen && adj(op, nx) {
			return p.nestedGroup(sc, w, fd, name)
		}
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, w.start, op.end, "a quantifier needs a ( ... ) group").withHint(w.s+":( ... )"))
	default:
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, w.start, w.end, "unknown member "+w.s, "token", w.s).withHint("one of .eq .neq .in .nin .null .some .none .every"))
	}
	p.skipValues(op)
	return nil
}

func (p *parser) nullMember(w, op token, fd Field) *qnode {
	vals := p.valueList(op)
	if len(vals) == 0 {
		return nil
	}
	l := strings.ToLower(vals[0].s)
	if len(vals) != 1 || l != "true" && l != "false" || op.s != ":" || !has(fd.Ops, "null") {
		p.diags = append(p.diags, qdiag(QLUnknownValue, vals[0].start, vals[len(vals)-1].end, "expected true or false", "field", fd.Key).withHint("true or false"))
		return nil
	}
	return &qnode{kind: kLeaf, key: fd.Key, op: "null", val: l == "true", card: fd.Cardinality, ops: fd.Ops, start: w.start, end: vals[0].end}
}
