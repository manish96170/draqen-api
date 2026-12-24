package fieldcfg

import (
	"encoding/json"
	"slices"
	"unicode/utf8"

	"github.com/google/uuid"
)

func nonNilIDs(s []uuid.UUID) []uuid.UUID {
	if s == nil {
		return []uuid.UUID{}
	}
	return s
}

func i18n(p string, raw json.RawMessage) (map[string]string, error) {
	var m map[string]string
	if !strict(raw, &m) || len(m) == 0 || len(m) > maxLangs {
		return nil, invalidAt(p, "invalid", "Expected 1 to 50 languages.")
	}
	for l, v := range m {
		if l == "" || len(l) > 20 || utf8.RuneCountInString(v) > maxText {
			return nil, invalidAt(p, "too_long", "A language tag or text is too long.")
		}
	}
	return m, nil
}

func placement(p string, raw json.RawMessage) (map[string]bool, error) {
	var m map[string]bool
	if !strict(raw, &m) || len(m) == 0 {
		return nil, invalidAt(p, "invalid", "Expected a placement object.")
	}
	for k := range m {
		if !slices.Contains(placements, k) {
			return nil, invalidAt(p, "invalid_enum", "Unknown placement key.")
		}
	}
	return m, nil
}
