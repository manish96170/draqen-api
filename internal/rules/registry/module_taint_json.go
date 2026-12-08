package registry

import (
	"encoding/json"
	"fmt"

	"github.com/manish96170/draqen-api/internal/rules/smart"
)

// Taint names as the registry JSON spells them (F18 8.5).
const (
	TaintCustomerSafe = "customer_safe"
	TaintInternal     = "internal"
)

// TaintName is the JSON name of t.
func TaintName(t smart.Taint) string {
	if t == smart.CustomerSafe {
		return TaintCustomerSafe
	}
	return TaintInternal
}

// leafJSON is the wire form of a Leaf.
type leafJSON struct {
	Path  string `json:"path"`
	Type  string `json:"type"`
	Taint string `json:"taint"`
}

// MarshalJSON writes the taint by name.
func (l Leaf) MarshalJSON() ([]byte, error) {
	return json.Marshal(leafJSON{Path: l.Path, Type: l.Type, Taint: TaintName(l.Taint)})
}

// UnmarshalJSON reads a leaf written by MarshalJSON.
func (l *Leaf) UnmarshalJSON(b []byte) error {
	var w leafJSON
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	switch w.Taint {
	case TaintCustomerSafe:
		l.Taint = smart.CustomerSafe
	case TaintInternal:
		l.Taint = smart.Internal
	default:
		return fmt.Errorf("registry: unknown taint %q", w.Taint)
	}
	l.Path, l.Type = w.Path, w.Type
	return nil
}
