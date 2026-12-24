package filter

import "strings"

// rowKey is the key that identifies a related row: id, or the only key of a registry without one (domain).
func rowKey(fd Field) string {
	sub, _ := NestedFields(fd.Nested)
	if _, ok := find(sub, "id"); !ok && len(sub) > 0 {
		return sub[0].Key
	}
	return "id"
}

// haveIDs lists the identifiers of the value of an id field: one for a to-one relation, one per row for a to-many relation.
func (r *run) haveIDs(fd Field, val any) ([]string, error) {
	rows, err := r.rows(fd, val)
	if err != nil {
		return nil, err
	}
	key := rowKey(fd)
	out := make([]string, 0, len(rows))
	for _, rw := range rows {
		switch s := rw[key].(type) {
		case string:
			out = append(out, s)
		case nil:
		default:
			return nil, badSnap(fd.Key)
		}
	}
	return out, nil
}

// wantIDs resolves the operands: `me` and `mine` against the viewer, uuids as they are, anything else (identifiers, team keys, cycle
// names) through the Resolver. A reference the viewer cannot read is an empty set, never an error (no existence leak, F07 4.3).
func (r *run) wantIDs(fd Field, ops []any) ([]string, bool, error) {
	var raws []string
	for _, o := range ops {
		s, ok := o.(string)
		if !ok {
			return nil, false, bad("a string is expected")
		}
		raws = append(raws, s)
	}
	if !refTypes[fd.Type] || fd.Custom {
		return r.plainIDs(fd, raws), false, nil
	}
	key := fd.Type + "\x00" + strings.Join(raws, "\x00")
	if a, ok := r.refs[key]; ok {
		return a.ids, true, a.err
	}
	set, err := ResolveIDs(r.ctx, r.ec.Resolver, r.ec.Viewer, fd.Type, raws)
	r.refs[key] = refAnswer{ids: set.IDs, err: err}
	return set.IDs, true, err
}

type refAnswer struct {
	ids []string
	err error
}

// plainIDs: custom select, user and multi fields hold option keys or ids; only `me` is special (the type of a custom user field is
// not kept by the registry, a select option literally named me is read as the viewer: documented gap).
func (r *run) plainIDs(fd Field, raws []string) []string {
	out := make([]string, len(raws))
	for i, s := range raws {
		if fd.Custom && s == "me" && r.ec.Viewer.UserID != "" {
			s = r.ec.Viewer.UserID
		}
		out[i] = s
	}
	return out
}

// idCmp: eq and in are "equals one of" (to-many: contains one of), neq and nin the null-safe complement (to-many: contains none).
func (r *run) idCmp(fd Field, op string, operand, val any) (Tri, error) {
	ops, err := operands(op, operand)
	if err != nil {
		return TriUnknown, err
	}
	if err := r.charge(len(ops)); err != nil {
		return TriUnknown, err
	}
	want, fold, err := r.wantIDs(fd, ops)
	if err != nil {
		return TriUnknown, err
	}
	have, err := r.haveIDs(fd, val)
	if err != nil {
		return TriUnknown, err
	}
	if err := r.charge(len(have)); err != nil {
		return TriUnknown, err
	}
	set := make(map[string]bool, len(want))
	for _, w := range want {
		set[idKey(w, fold)] = true
	}
	hit := false
	for _, h := range have {
		hit = hit || set[idKey(h, fold)]
	}
	return triOf(hit == positive(op)), nil
}

func idKey(s string, fold bool) string {
	if fold {
		return strings.ToLower(s)
	}
	return s
}
