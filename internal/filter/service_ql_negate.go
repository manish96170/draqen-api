package filter

// flips maps each comparator to its negation and back (F07 8.4.2). The lt/gte pairs follow the doc, so a negated comparison is not SQL NOT.
var flips = map[string]string{
	"eq": "neq", "neq": "eq", "in": "nin", "nin": "in", "lt": "gte", "gte": "lt", "lte": "gt", "gt": "lte",
	"eqIgnoreCase": "neqIgnoreCase", "neqIgnoreCase": "eqIgnoreCase", "contains": "notContains", "notContains": "contains",
	"containsIgnoreCase": "notContainsIgnoreCase", "notContainsIgnoreCase": "containsIgnoreCase",
	"startsWith": "notStartsWith", "notStartsWith": "startsWith", "endsWith": "notEndsWith", "notEndsWith": "endsWith",
}

// negator pushes NOT down to the leaves (De Morgan on and/or) and reports negations a field cannot express.
type negator struct{ diags *[]Diag }

func (g negator) neg(n *qnode) *qnode {
	if n == nil {
		return nil
	}
	switch n.kind {
	case kAnd, kOr:
		kind := kOr
		if n.kind == kOr {
			kind = kAnd
		}
		kids := make([]*qnode, 0, len(n.kids))
		for _, k := range n.kids {
			kids = append(kids, g.neg(k))
		}
		return mkList(kind, kids)
	case kFree:
		c := *n
		c.neg = !n.neg
		return &c
	case kNest:
		return g.negNest(n)
	case kWith:
		*g.diags = append(*g.diags, qdiag(QLNegationUnsupported, n.start, n.end, "a with group cannot be negated").withHint("negate its members one by one"))
		return nil
	}
	return g.negLeaf(n)
}

// negNest flips the quantifier of a relation filter: some and none swap, every becomes some of the negated filter, and a to-one relation
// negates inside.
func (g negator) negNest(n *qnode) *qnode {
	c := *n
	q := n.quant
	empty := len(n.kids) == 0
	if q == "" && n.card == "many" && !empty {
		q = "some"
	}
	switch {
	case q == "some":
		c.quant = "none"
	case q == "none":
		c.quant = "some"
	case empty:
		*g.diags = append(*g.diags, qdiag(QLNegationUnsupported, n.start, n.end, "this term cannot be negated").withHint("an empty group has no negation"))
		return nil
	case q == "every":
		c.quant = "some"
		c.kids = []*qnode{g.neg(n.kids[0])}
	default:
		c.kids = []*qnode{g.neg(n.kids[0])}
	}
	if !empty && c.kids[0] == nil {
		return nil
	}
	return &c
}

func (g negator) negLeaf(n *qnode) *qnode {
	if n.op == "null" {
		c := *n
		c.val = n.val == false
		return &c
	}
	if n.path != "" && n.card == "many" {
		inner := &qnode{kind: kLeaf, key: n.path, op: n.op, val: n.val, ops: n.ops, start: n.start, end: n.end}
		return &qnode{kind: kNest, key: n.key, quant: "none", card: n.card, kids: []*qnode{inner}, start: n.start, end: n.end}
	}
	f, ok := flips[n.op]
	if !ok || n.ops != nil && !has(n.ops, f) {
		*g.diags = append(*g.diags, qdiag(QLNegationUnsupported, n.start, n.end, "this term cannot be negated").withHint("use the opposite operator"))
		return nil
	}
	c := *n
	c.op = f
	return &c
}
