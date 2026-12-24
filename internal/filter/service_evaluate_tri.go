package filter

// Tri is a three-valued truth value (F07 8.2.4). The zero value is TriUnknown, so a result that was never set can not read as a
// definite answer. Unknown means the snapshot does not hold what the filter needs (a field or a to-many relation that is absent).
type Tri int8

// The three truth values.
const (
	TriUnknown Tri = iota
	TriFalse
	TriTrue
)

func (t Tri) String() string {
	switch t {
	case TriFalse:
		return "false"
	case TriTrue:
		return "true"
	}
	return "unknown"
}

func triOf(b bool) Tri {
	if b {
		return TriTrue
	}
	return TriFalse
}

// and is Kleene conjunction: False beats Unknown, Unknown beats True.
func (t Tri) and(o Tri) Tri {
	switch {
	case t == TriFalse || o == TriFalse:
		return TriFalse
	case t == TriUnknown || o == TriUnknown:
		return TriUnknown
	}
	return TriTrue
}

// or is Kleene disjunction: True beats Unknown, Unknown beats False.
func (t Tri) or(o Tri) Tri {
	switch {
	case t == TriTrue || o == TriTrue:
		return TriTrue
	case t == TriUnknown || o == TriUnknown:
		return TriUnknown
	}
	return TriFalse
}

func (t Tri) not() Tri {
	switch t {
	case TriTrue:
		return TriFalse
	case TriFalse:
		return TriTrue
	}
	return TriUnknown
}
