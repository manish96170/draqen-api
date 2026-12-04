package settings

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Bounds on a JSON number accepted anywhere in a setting value or default: the schema validator and big.Rat turn the text into an exact rational,
// and an exponent such as 1e1000000000 makes that panic (a bound ignored by jsonschema) or cost memory. The float64 range is 1e308, so nothing a
// setting legitimately holds comes near these limits. PostgreSQL jsonb writes an exponent form out in full (1e400 comes back as 1 and 400 zeros), and
// what it hands back must be accepted again: a number with an exponent has at most 400 characters and an exponent within 400, so its expanded form
// has at most about 800 characters, and a number without an exponent may have up to 1000.
const (
	maxExpText   = 400
	maxPlainText = 1000
	maxExponent  = 400
)

var errNumberRange = errors.New("settings: a number is outside the accepted range")

func numberBounded(text string) bool {
	i := strings.IndexAny(text, "eE")
	if i < 0 {
		return len(text) <= maxPlainText
	}
	e, err := strconv.Atoi(strings.TrimPrefix(text[i+1:], "+"))
	return len(text) <= maxExpText && err == nil && e >= -maxExponent && e <= maxExponent
}

// boundedNumbers walks a value decoded by decodeExact (arrays, objects, numbers) and says whether every number is within the bounds.
func boundedNumbers(v any) bool {
	switch x := v.(type) {
	case json.Number:
		return numberBounded(string(x))
	case []any:
		for _, e := range x {
			if !boundedNumbers(e) {
				return false
			}
		}
	case map[string]any:
		for _, e := range x {
			if !boundedNumbers(e) {
				return false
			}
		}
	}
	return true
}
