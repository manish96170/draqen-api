package filter

// quantify runs a nested filter over the related rows. some: EXISTS, none: NOT EXISTS, every: no row that does not match (an empty set
// is true). A to-one relation is a set of zero or one row, so a nested filter on a missing to-one row does not match.
func (r *run) quantify(fd Field, q string, v any, val any, present bool, depth int) (Tri, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return TriUnknown, bad("%s takes a filter object", q)
	}
	sub, ok := NestedFields(fd.Nested)
	if !ok {
		return TriUnknown, bad("%q has no nested filter", fd.Key)
	}
	if !present {
		return TriUnknown, nil
	}
	rows, err := r.rows(fd, val)
	if err != nil {
		return TriUnknown, err
	}
	out := triOf(q == "every")
	for _, rw := range rows {
		if err := r.charge(1); err != nil {
			return TriUnknown, err
		}
		t, err := r.filter(scp{fields: sub}, m, rw, depth+1)
		if err != nil {
			return TriUnknown, err
		}
		if q == "every" {
			if out = out.and(t); out == TriFalse {
				break
			}
		} else if out = out.or(t); out == TriTrue {
			break
		}
	}
	if q == "none" {
		out = out.not()
	}
	return out, nil
}

// rows lists the related rows of a relation value: nil is the empty set, a string is a row holding only its key, a to-one value is
// one row and a to-many value a list.
func (r *run) rows(fd Field, val any) ([]Snapshot, error) {
	var els []any
	switch t := val.(type) {
	case nil:
	case []any:
		els = t
	case []string:
		for _, s := range t {
			els = append(els, s)
		}
	default:
		els = []any{val}
	}
	if len(els) > 0 && (fd.Cardinality == "many") != isList(val) {
		return nil, badSnap(fd.Key)
	}
	if err := r.charge(len(els)); err != nil {
		return nil, err
	}
	key := rowKey(fd)
	out := make([]Snapshot, 0, len(els))
	for _, el := range els {
		switch t := el.(type) {
		case nil:
		case Snapshot:
			out = append(out, t)
		case string:
			out = append(out, Snapshot{key: t})
		default:
			return nil, badSnap(fd.Key)
		}
	}
	return out, nil
}

func isList(v any) bool {
	switch v.(type) {
	case []any, []string:
		return true
	}
	return false
}
