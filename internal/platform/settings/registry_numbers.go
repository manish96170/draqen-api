package settings

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
)

// Bounds on a JSON number accepted anywhere in a setting value or default: the schema validator and big.Rat turn the text into an exact rational,
// and an exponent such as 1e1000000000 makes that panic (a bound ignored by jsonschema) or cost memory. The float64 range is 1e308, so nothing
// a setting legitimately holds comes near these limits.
const (
	maxNumberText = 400
	maxExponent   = 400
)

var errNumberRange = errors.New("settings: a number is outside the accepted range")

func numberBounded(text string) bool {
	if len(text) > maxNumberText {
		return false
	}
	if i := strings.IndexAny(text, "eE"); i >= 0 {
		e, err := strconv.Atoi(strings.TrimPrefix(text[i+1:], "+"))
		return err == nil && e >= -maxExponent && e <= maxExponent
	}
	return true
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
