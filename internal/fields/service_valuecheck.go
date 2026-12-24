package fields

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ValueFacts answers the two questions a value check cannot decide from the definition alone. A failing read is an error and denies the
// value: a missing fact is never read as "allowed".
type ValueFacts interface {
	// OptionState reports whether the option belongs to the field and whether it is archived.
	OptionState(ctx context.Context, field, option uuid.UUID) (exists, archived bool, err error)
	// UserAllowed reports whether the user may be the value of a user field with cfg: a live member of the workspace who holds one of the
	// allowed roles or is in one of the allowed groups (no restriction when both lists are empty), a customer only with allow_customers.
	UserAllowed(ctx context.Context, user uuid.UUID, cfg UserConfig) (bool, error)
}

// Value is one value to check. Previous is the stored value: a select value that did not change keeps passing when its option was archived since
// (RULE-41: archived options render for old values and cannot be newly chosen).
type Value struct {
	FieldID  uuid.UUID
	Type     string
	Config   Config
	Raw      json.RawMessage
	Previous json.RawMessage
}

// CheckValue validates one value of a field against its type_config (RULE-42). A null value clears the field and always passes (required rules
// belong to the resolver). The path of every failure is custom_fields.<key>; the caller supplies key.
func CheckValue(ctx context.Context, facts ValueFacts, key string, v Value) error {
	path := "custom_fields." + key
	raw := bytes.TrimSpace(v.Raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	switch v.Type {
	case "text":
		return checkTextValue(path, v.Config, raw)
	case "number":
		return checkNumberValue(path, v.Config, raw)
	case "date":
		return checkDateValue(path, v.Config, raw)
	case "checkbox":
		if !bytes.Equal(raw, []byte("true")) && !bytes.Equal(raw, []byte("false")) {
			return invalid(path, "invalid_type", "Expected true or false.")
		}
		return nil
	case "select":
		return checkSelectValue(ctx, facts, path, v, raw)
	case "user":
		return checkUserValue(ctx, facts, path, v.Config, raw)
	}
	return invalid(path, "invalid_type", "This field type cannot hold a value yet.")
}

func checkTextValue(path string, c Config, raw json.RawMessage) error {
	var s string
	if json.Unmarshal(raw, &s) != nil || !utf8.ValidString(s) {
		return invalid(path, "invalid_type", "Expected a string.")
	}
	t := c.Text
	if t == nil {
		return invalid(path, "invalid", "The field has no text configuration.")
	}
	if utf8.RuneCountInString(s) > t.MaxLength {
		return invalid(path, "too_long", fmt.Sprintf("At most %d characters.", t.MaxLength))
	}
	if !t.Multiline && strings.ContainsAny(s, "\r\n") {
		return invalid(path, "invalid", "The field is single line.")
	}
	if c.re != nil && !c.re.MatchString(s) {
		return invalid(path, "invalid", "The value does not match the pattern.")
	}
	return nil
}

func checkNumberValue(path string, c Config, raw json.RawMessage) error {
	var f float64
	if json.Unmarshal(raw, &f) != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return invalid(path, "invalid_type", "Expected a number.")
	}
	n := c.Number
	if n == nil {
		return invalid(path, "invalid", "The field has no number configuration.")
	}
	if (n.Min != nil && f < *n.Min) || (n.Max != nil && f > *n.Max) {
		return invalid(path, "invalid", "The number is out of range.")
	}
	scale := math.Pow10(n.Precision)
	if math.Abs(f)*scale > maxNumberAbs*scale || math.Abs(f*scale-math.Round(f*scale)) > 1e-6*math.Max(1, math.Abs(f*scale)) {
		return invalid(path, "invalid", fmt.Sprintf("At most %d decimal places.", n.Precision))
	}
	return nil
}

func checkDateValue(path string, c Config, raw json.RawMessage) error {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return invalid(path, "invalid_type", "Expected a date string.")
	}
	d := c.Date
	if d == nil {
		return invalid(path, "invalid", "The field has no date configuration.")
	}
	day := s
	if d.WithTime {
		day = s[:min(len(s), len(dateLayout))]
		if _, err := parseTimestamp(s); err != nil {
			return invalid(path, "invalid_date", "Expected an RFC 3339 timestamp.")
		}
	}
	t, ok := parseDay(&day)
	if !ok || (!d.WithTime && len(s) != len(dateLayout)) {
		return invalid(path, "invalid_date", "Expected a date, YYYY-MM-DD.")
	}
	if lo, _ := parseDay(d.Min); d.Min != nil && t.Before(lo) {
		return invalid(path, "invalid", "The date is before the minimum.")
	}
	if hi, _ := parseDay(d.Max); d.Max != nil && t.After(hi) {
		return invalid(path, "invalid", "The date is after the maximum.")
	}
	return nil
}
