package filter

var refTypes = map[string]bool{
	TID: true, TUser: true, TTeam: true, TLabel: true, TStatus: true, TProject: true, TCycle: true, TMilestone: true,
	TComponent: true, TIssueType: true, TCustomer: true, TVersion: true, TSecurityLevel: true,
}

// longText fields compile `contains*` to full text search in SQL (F07 4.2), which has no Go equivalent: those results are Unknown.
var longText = map[string]bool{"description": true, "acceptance_criteria": true, "resolution_notes": true}

// compare evaluates one comparator on one field. present is false when the snapshot lacks the key or the field is not evaluable
// locally: the result is then Unknown. A present nil is SQL NULL: positive comparators are False, the null-safe negations True.
func (r *run) compare(fd Field, op string, operand any, val any, present bool) (Tri, error) {
	if !has(fd.Ops, op) {
		return TriUnknown, bad("operator %q is not available for %q", op, fd.Key)
	}
	if err := r.charge(1); err != nil {
		return TriUnknown, err
	}
	if !present {
		return TriUnknown, nil
	}
	if op == "null" {
		want, ok := operand.(bool)
		if !ok {
			return TriUnknown, bad("null takes true or false")
		}
		empty, err := r.isNull(fd, val)
		return triOf(empty == want), err
	}
	switch {
	case fd.Cardinality == "many" || refTypes[fd.Type]:
		return r.idCmp(fd, op, operand, val)
	case fd.Type == TNumber:
		return r.numCmp(fd, op, operand, val)
	case fd.Type == TBool:
		return r.boolCmp(op, operand, val)
	case fd.Type == TDate || fd.Type == TDatetime:
		return r.dateCmp(fd, op, operand, val)
	case fd.Type == TEnum:
		return r.enumCmp(fd, op, operand, val)
	case fd.Type == TString:
		return r.strCmp(fd, op, operand, val)
	}
	return TriUnknown, nil
}

func (r *run) isNull(fd Field, val any) (bool, error) {
	if fd.Cardinality != "many" {
		return val == nil, nil
	}
	rows, err := r.rows(fd, val)
	return len(rows) == 0, err
}

// operands returns the values of a comparator: the elements of in and nin, one value otherwise.
func operands(op string, v any) ([]any, error) {
	if op == "in" || op == "nin" {
		arr, ok := v.([]any)
		if !ok {
			return nil, bad("%s takes an array", op)
		}
		if len(arr) > MaxInValues {
			return nil, bad("%s has more than %d values", op, MaxInValues)
		}
		return arr, nil
	}
	return []any{v}, nil
}

// positive is true for the comparators whose result on NULL is False; the others are the null-safe negations.
func positive(op string) bool {
	switch op {
	case "neq", "nin", "neqIgnoreCase", "notStartsWith", "notEndsWith", "notContains", "notContainsIgnoreCase":
		return false
	}
	return true
}

func nullResult(op string) Tri { return triOf(!positive(op)) }

func (r *run) boolCmp(op string, operand, val any) (Tri, error) {
	if val == nil {
		return nullResult(op), nil
	}
	b, ok := val.(bool)
	w, ok2 := operand.(bool)
	if !ok {
		return TriUnknown, badSnap("bool")
	}
	if !ok2 {
		return TriUnknown, bad("a boolean is expected")
	}
	return triOf((b == w) == (op == "eq")), nil
}

func (r *run) enumCmp(fd Field, op string, operand, val any) (Tri, error) {
	if val == nil {
		return nullResult(op), nil
	}
	s, ok := val.(string)
	if !ok {
		return TriUnknown, badSnap(fd.Key)
	}
	ops, err := operands(op, operand)
	if err != nil {
		return TriUnknown, err
	}
	hit := false
	for _, o := range ops {
		w, ok := o.(string)
		if !ok || !has(fd.Values, w) {
			return TriUnknown, bad("not one of %v", fd.Values)
		}
		hit = hit || w == s
	}
	return triOf(hit == positive(op)), nil
}

func (r *run) numCmp(fd Field, op string, operand, val any) (Tri, error) {
	if val == nil {
		return nullResult(op), nil
	}
	x, ok := asFloat(val)
	if !ok {
		return TriUnknown, badSnap(fd.Key)
	}
	ops, err := operands(op, operand)
	if err != nil {
		return TriUnknown, err
	}
	hit := false
	for _, o := range ops {
		w, ok := asFloat(o)
		if !ok {
			return TriUnknown, bad("a number is expected")
		}
		hit = hit || numHit(op, x, w)
	}
	return triOf(hit == positive(op)), nil
}

func numHit(op string, x, w float64) bool {
	switch op {
	case "lt":
		return x < w
	case "lte":
		return x <= w
	case "gt":
		return x > w
	case "gte":
		return x >= w
	}
	return x == w
}
