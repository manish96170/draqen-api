package filter

type scp struct {
	fields []Field
	custom bool
}

func (r *run) root(e Entity, ast AST, row Snapshot) (Tri, error) {
	return r.filter(scp{Registry(e), SupportsCustom(e)}, ast, row, 1)
}

// filter ANDs every key of f (Kleene). Depth is counted as Validate counts it, so an unvalidated document can not recurse unboundedly.
func (r *run) filter(sc scp, f map[string]any, row Snapshot, depth int) (Tri, error) {
	if depth > MaxDepth {
		return TriUnknown, bad("nested deeper than %d levels", MaxDepth)
	}
	out := TriTrue
	for _, k := range sortedKeys(f) {
		var t Tri
		var err error
		if k == "and" || k == "or" {
			t, err = r.group(sc, k, f[k], row, depth)
		} else if fd, ok := r.lookup(sc, k); ok {
			t, err = r.field(sc, fd, f[k], row, depth)
		} else {
			err = bad("unknown field %q", k)
		}
		if err != nil {
			return TriUnknown, err
		}
		if out = out.and(t); out == TriFalse {
			break
		}
	}
	return out, nil
}

func (r *run) lookup(sc scp, k string) (Field, bool) {
	if ck, ok := customKey(k); ok && sc.custom {
		if r.ec.Access.Custom == nil {
			return Field{}, false
		}
		def, ok := r.ec.Access.Custom.Lookup(ck)
		if !ok || def.Archived {
			return Field{}, false
		}
		return customField(k, def.Type)
	}
	return find(sc.fields, k)
}

// group: empty and is true, empty or is false (F07 4.2).
func (r *run) group(sc scp, k string, v any, row Snapshot, depth int) (Tri, error) {
	arr, ok := v.([]any)
	if !ok || len(arr) > MaxCombinatorSize {
		return TriUnknown, bad("%s takes an array of at most %d filters", k, MaxCombinatorSize)
	}
	out := triOf(k == "and")
	for i, el := range arr {
		m, ok := el.(map[string]any)
		if !ok {
			return TriUnknown, bad("%s[%d] is not a filter", k, i)
		}
		if err := r.charge(1); err != nil {
			return TriUnknown, err
		}
		t, err := r.filter(sc, m, row, depth+1)
		if err != nil {
			return TriUnknown, err
		}
		if k == "and" {
			out = out.and(t)
		} else {
			out = out.or(t)
		}
	}
	return out, nil
}

// field applies the comparators, quantifiers and the direct nested filter of one field; all of them are ANDed.
func (r *run) field(sc scp, fd Field, v any, row Snapshot, depth int) (Tri, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return TriUnknown, bad("the value of %q is a comparator object", fd.Key)
	}
	val, present := row[fd.Key]
	out, nested := TriTrue, map[string]any{}
	for _, op := range sortedKeys(obj) {
		var t Tri
		var err error
		switch {
		case comparatorOps[op]:
			t, err = r.compare(fd, op, obj[op], val, present && fd.Local)
		case quantifiers[op]:
			t, err = r.quantify(fd, op, obj[op], val, present && fd.Local, depth)
		default:
			nested[op] = obj[op]
			continue
		}
		if err != nil {
			return TriUnknown, err
		}
		out = out.and(t)
	}
	if len(nested) > 0 {
		t, err := r.quantify(fd, "some", nested, val, present && fd.Local, depth)
		if err != nil {
			return TriUnknown, err
		}
		out = out.and(t)
	}
	return out, nil
}
