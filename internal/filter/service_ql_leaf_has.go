package filter

import "strings"

func (p *parser) hasTerm(sc qscope, t, op token, isNo bool) *qnode {
	vals := p.valueList(op)
	if len(vals) == 0 {
		return nil
	}
	v := vals[0]
	fd, path, mod, st := sc.resolve(v.s)
	if len(vals) > 1 {
		last := vals[len(vals)-1]
		p.diags = append(p.diags, qdiag(QLUnexpectedToken, v.end, last.end, "has and no take one field").withHint("write one field, or several has: terms"))
		return nil
	}
	if mod != "" || st == lkUnknown {
		p.unknownField(sc, token{kind: tWord, s: v.s, start: v.start, end: v.end}, v.s)
		return nil
	}
	if st == lkForbidden {
		p.diags = append(p.diags, qdiag(QLFieldForbidden, v.start, v.end, "field "+fd.Key+" is not available", "field", fd.Key))
		return nil
	}
	tf := target(fd, path)
	if !has(tf.Ops, "null") {
		p.badOp(t, op, tf)
		return nil
	}
	return &qnode{kind: kLeaf, key: fd.Key, path: path, op: "null", val: isNo, card: fd.Cardinality, ops: tf.Ops, start: t.start, end: v.end}
}

var isTerms = map[string][]string{"open": {"triage", "backlog", "unstarted", "started"}, "closed": {"completed", "canceled"}}

// isTerm handles is:open, is:closed and is:unassigned (issues only).
func (p *parser) isTerm(sc qscope, t, op token) *qnode {
	vals := p.valueList(op)
	if len(vals) == 0 {
		return nil
	}
	v := vals[0]
	l := strings.ToLower(v.s)
	_, hasState := find(sc.fields, "state")
	_, hasAssignee := find(sc.fields, "assignee")
	switch {
	case len(vals) == 1 && hasState && isTerms[l] != nil:
		in := make([]any, len(isTerms[l]))
		for i, s := range isTerms[l] {
			in[i] = s
		}
		return &qnode{kind: kLeaf, key: "state", path: "type", op: "in", val: in, card: "one", start: t.start, end: v.end}
	case len(vals) == 1 && hasAssignee && l == "unassigned":
		return &qnode{kind: kLeaf, key: "assignee", op: "null", val: true, card: "many", start: t.start, end: v.end}
	}
	d := qdiag(QLUnknownValue, v.start, v.end, "unknown value "+v.s+" for is", "field", "is", "value", v.s).withHint("one of: open, closed, unassigned")
	p.diags = append(p.diags, d.suggest(v.start, v.end, nearest(v.s, []string{"open", "closed", "unassigned"}, 3)...))
	return nil
}
