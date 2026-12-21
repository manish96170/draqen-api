package filter

var cmpOps = map[string]string{"<": "lt", "<=": "lte", ">": "gt", ">=": "gte"}

type qleaf struct {
	path, op string
	val      any
	tf       Field
}

// target returns the field a comparator applies to: the field itself or the nested field of its relation.
func target(fd Field, path string) Field {
	if path == "" {
		return fd
	}
	f, _ := subField(fd, path)
	return f
}

// fieldLeaf turns one field term with its values into a tree node (F07 8.4.2). != and !: are the negation of the positive comparator,
// pushed down like -f:v.
func (p *parser) fieldLeaf(t, op token, fd Field, path, mod string, vals []qval) *qnode {
	end := vals[len(vals)-1].end
	var leaves []qleaf
	if c, ok := cmpOps[op.s]; ok {
		leaves = p.compare(t, op, fd, path, mod, c, vals)
	} else {
		leaves = p.equality(t, op, fd, path, mod, vals)
	}
	var nodes []*qnode
	for _, l := range leaves {
		nodes = append(nodes, &qnode{kind: kLeaf, key: fd.Key, path: l.path, op: l.op, val: l.val, card: fd.Cardinality, ops: l.tf.Ops, start: t.start, end: end})
	}
	n := mkList(kOr, nodes)
	if op.s == "!=" || op.s == "!:" {
		return p.negate.neg(n)
	}
	return n
}

func (p *parser) badOp(t, op token, fd Field) {
	p.diags = append(p.diags, qdiag(QLBadOperatorForType, t.start, op.end, "operator "+op.s+" is not available for "+fd.Key, "field", fd.Key, "operator", op.s).withHint(opsHint(fd)))
}

func (p *parser) compare(t, op token, fd Field, path, mod, c string, vals []qval) []qleaf {
	tf := target(fd, path)
	if mod != "" || len(vals) != 1 || !has(tf.Ops, c) {
		p.badOp(t, op, tf)
		return nil
	}
	v, ok := p.value(tf, vals[0])
	if !ok {
		return nil
	}
	return []qleaf{{path, c, v, tf}}
}

// equality builds the leaves of f:v, f=v, f!=v and f.mod:v. Values with the same equality comparator join into one `in`.
func (p *parser) equality(t, op token, fd Field, path, mod string, vals []qval) []qleaf {
	var out []qleaf
	var eq []qleaf
	for _, v := range vals {
		pth, sugar := path, false
		if path == "" && mod == "" && fd.Nested != "" {
			pth = relSugar(fd, v.s)
			sugar = pth != ""
		}
		tf := target(fd, pth)
		c := comparator(op.s, mod, tf, sugar && pth == "name")
		if !has(tf.Ops, c) {
			p.badOp(t, op, tf)
			return nil
		}
		val, ok := p.value(tf, qval{sugarValue(pth, v.s), v.start, v.end})
		if !ok {
			continue
		}
		if c == "eq" {
			eq = append(eq, qleaf{pth, "in", val, tf})
			continue
		}
		out = append(out, qleaf{pth, c, val, tf})
	}
	return append(joinIn(eq), out...)
}

// joinIn merges the eq values per nested path into one eq or in.
func joinIn(eq []qleaf) []qleaf {
	var out []qleaf
	idx := map[string]int{}
	for _, l := range eq {
		i, seen := idx[l.path]
		if !seen {
			idx[l.path] = len(out)
			out = append(out, qleaf{l.path, "eq", l.val, l.tf})
			continue
		}
		if out[i].op == "eq" {
			out[i] = qleaf{l.path, "in", []any{out[i].val, l.val}, l.tf}
		} else {
			out[i].val = append(out[i].val.([]any), l.val)
		}
	}
	return out
}

// comparator picks the equality comparator: a modifier, FTS contains, the case-insensitive word match of a string field (F07 8.4.2) or eq.
func comparator(op, mod string, tf Field, nameSugar bool) string {
	switch {
	case mod != "":
		if c := modifiers[mod]; c == "contains" && tf.CIOnly && mod != "rcontains" {
			return "containsIgnoreCase"
		} else {
			return c
		}
	case nameSugar:
		return "eqIgnoreCase"
	case op != "=" && op != "!=" && tf.Type == TFTS:
		return "contains"
	case op != "=" && op != "!=" && tf.Type == TString && has(tf.Ops, "containsIgnoreCase"):
		return "containsIgnoreCase"
	}
	return "eq"
}

// value converts one value for field tf and reports a failed conversion at the value.
func (p *parser) value(tf Field, v qval) (any, bool) {
	out, d := convert(tf, v.s)
	if d == nil {
		return out, true
	}
	d.Start, d.End = v.start, v.end
	for i := range d.Suggestions {
		d.Suggestions[i].ReplaceStart, d.Suggestions[i].ReplaceEnd = v.start, v.end
	}
	p.diags = append(p.diags, *d)
	return nil, false
}
