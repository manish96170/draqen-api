package fieldcfg

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
)

// IsEmpty is RULE-17: absent, JSON null, an empty string or an empty array are empty; false and 0 are values.
func IsEmpty(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	switch {
	case len(t) == 0 || string(t) == "null" || string(t) == `""`:
		return true
	case t[0] == '[':
		var a []json.RawMessage
		return json.Unmarshal(t, &a) == nil && len(a) == 0
	}
	return false
}

func (s *Service) emptyIn(state any, field string) (bool, error) {
	raw, present, err := s.Reader.Value(state, field)
	if err != nil {
		return false, err
	}
	return !present || IsEmpty(raw), nil
}

// Values implements gates.FieldValues for the required_fields gate. A field is known when it is a built-in of the registry or Known says so for a
// custom reference (the gate interface carries no workspace, so the custom check is injected); unknown fields are ErrUnknownField (fail closed).
type Values struct {
	Reader ValueReader
	Known  func(ctx context.Context, field string) (bool, error)
}

// Empty reports whether the field of the After state is empty.
func (v Values) Empty(ctx context.Context, after any, field string) (bool, error) {
	ok, err := v.known(ctx, field)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrUnknownField
	}
	return (&Service{Reader: v.Reader}).emptyIn(after, field)
}

func (v Values) known(ctx context.Context, field string) (bool, error) {
	if v.Reader == nil {
		return false, ErrUnknownField
	}
	if key, ok := strings.CutPrefix(field, "builtin:"); ok {
		for i := range registry {
			if registry[i].Key == key {
				return true, nil
			}
		}
		return false, nil
	}
	if v.Known == nil || !strings.HasPrefix(field, "custom:") {
		return false, nil
	}
	return v.Known(ctx, field)
}
