package providers

// DataClass classifies the data of one segment.
type DataClass int

const (
	// DataStandard may go to an external provider when the workspace allows it.
	DataStandard DataClass = iota
	// DataSensitive may only go to an internal provider, whatever the workspace allows.
	DataSensitive
	// DataForbidden never goes to any provider (a scope switch is off).
	DataForbidden
)

// Policy is the per-workspace consent, resolved by the caller from translation settings.
type Policy struct {
	ExternalAllowed bool
}

// Allowed reports whether a segment of class c may be sent to a provider that is internal (local) or external.
func (p Policy) Allowed(c DataClass, local bool) bool {
	switch c {
	case DataStandard:
		return local || p.ExternalAllowed
	case DataSensitive:
		return local
	}
	return false
}

// Blocked is a segment the filter held back. It carries the index only, never text.
type Blocked struct {
	Index int
	Class DataClass
}

// Filter splits indexes idx into those that may go to a provider with the given locality and those blocked.
// classes may be shorter than the segment list or nil: a missing class is DataStandard.
func (p Policy) Filter(idx []int, classes []DataClass, local bool) (ok []int, blocked []Blocked) {
	for _, i := range idx {
		c := DataStandard
		if i < len(classes) {
			c = classes[i]
		}
		if p.Allowed(c, local) {
			ok = append(ok, i)
		} else {
			blocked = append(blocked, Blocked{Index: i, Class: c})
		}
	}
	return ok, blocked
}
