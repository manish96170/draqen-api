package filter

// field checks the value of one registry key: a comparator object, a relation (comparators on the id plus the some/every/none
// quantifiers plus a nested filter of the related entity), or both mixed in one object.
func (w *walker) field(sc scope, fd Field, v any, p string, depth, rel int) {
	obj, ok := v.(map[string]any)
	if !ok {
		w.add(p, CodeBadShape, "the value of %q is a comparator object", fd.Key)
		return
	}
	nested := map[string]any{}
	for _, op := range sortedKeys(obj) {
		op2 := p + "." + op
		switch {
		case comparatorOps[op]:
			w.cmp++
			w.comparator(fd, op, obj[op], op2)
		case quantifiers[op]:
			w.quantifier(sc, fd, op, obj[op], op2, depth, rel)
		default:
			nested[op] = obj[op]
		}
	}
	if len(nested) > 0 {
		w.nestedFilter(sc, fd, nested, p, depth, rel, false)
	}
}

func (w *walker) quantifier(sc scope, fd Field, q string, v any, p string, depth, rel int) {
	if !has(fd.Ops, q) {
		w.add(p, CodeBadOperator, "operator %q is not available for %q", q, fd.Key)
		return
	}
	m, ok := v.(map[string]any)
	if !ok {
		w.add(p, CodeBadShape, "%s takes a filter object", q)
		return
	}
	w.nestedFilter(sc, fd, m, p, depth, rel, true)
}

// nestedFilter checks a filter on the related entity. An explicit quantifier, or any nested filter on a to-many relation, is an EXISTS;
// a nested filter on a to-one relation is a join identified by its relation path from the root (the compiler needs one alias per path); the same path reused is one join.
func (w *walker) nestedFilter(sc scope, fd Field, m map[string]any, p string, depth, rel int, quant bool) {
	sub, ok := NestedFields(fd.Nested)
	if !ok {
		w.add(p, CodeBadOperator, "%q has no nested filter", fd.Key)
		return
	}
	if fd.Cardinality == "many" || quant {
		w.exists++
	} else {
		w.joins[sc.path+"/"+fd.Key] = true
	}
	if len(m) == 0 {
		return
	}
	w.filter(scope{fields: sub, path: sc.path + "/" + fd.Key}, m, p, depth+1, rel+1)
}
