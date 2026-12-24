package fields

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

func checkText(in *TextConfig) (*TextConfig, *regexp.Regexp, error) {
	t := TextConfig{MaxLength: defaultTextLength}
	if in != nil {
		t = *in
	}
	if t.MaxLength == 0 {
		t.MaxLength = defaultTextLength
	}
	if t.MaxLength < 1 || t.MaxLength > maxTextLength {
		return nil, nil, tcErr(".text.max_length", "invalid", fmt.Sprintf("max_length is 1 to %d.", maxTextLength))
	}
	if t.Regex == nil {
		return &t, nil, nil
	}
	if *t.Regex == "" || len(*t.Regex) > maxRegexLen || !utf8.ValidString(*t.Regex) {
		return nil, nil, tcErr(".text.regex", "invalid", "regex is empty, not UTF-8 or too long.")
	}
	re, err := regexp.Compile(*t.Regex)
	if err != nil {
		return nil, nil, tcErr(".text.regex", "invalid", "regex is not a valid RE2 expression.")
	}
	return &t, re, nil
}

func finite(v *float64) bool { return v == nil || (!math.IsNaN(*v) && math.Abs(*v) <= maxNumberAbs) }

func checkNumber(in *NumberConfig) (*NumberConfig, error) {
	n := NumberConfig{}
	if in != nil {
		n = *in
	}
	switch {
	case !finite(n.Min), !finite(n.Max):
		return nil, tcErr(".number", "invalid", "min and max must be finite and within 1e15.")
	case n.Min != nil && n.Max != nil && *n.Min > *n.Max:
		return nil, tcErr(".number.min", "invalid", "min is above max.")
	case n.Precision < 0 || n.Precision > maxPrecision:
		return nil, tcErr(".number.precision", "invalid", fmt.Sprintf("precision is 0 to %d.", maxPrecision))
	case n.Unit != nil && (strings.TrimSpace(*n.Unit) == "" || utf8.RuneCountInString(*n.Unit) > maxUnitLen || !utf8.ValidString(*n.Unit)):
		return nil, tcErr(".number.unit", "invalid", fmt.Sprintf("unit is 1 to %d characters.", maxUnitLen))
	}
	return &n, nil
}

func parseDay(s *string) (time.Time, bool) {
	if s == nil {
		return time.Time{}, true
	}
	t, err := time.Parse(dateLayout, *s)
	return t, err == nil
}

func checkDate(in *DateConfig) (*DateConfig, error) {
	d := DateConfig{}
	if in != nil {
		d = *in
	}
	lo, okLo := parseDay(d.Min)
	hi, okHi := parseDay(d.Max)
	switch {
	case !okLo:
		return nil, tcErr(".date.min", "invalid_date", "min is a date, YYYY-MM-DD.")
	case !okHi:
		return nil, tcErr(".date.max", "invalid_date", "max is a date, YYYY-MM-DD.")
	case d.Min != nil && d.Max != nil && lo.After(hi):
		return nil, tcErr(".date.min", "invalid", "min is after max.")
	}
	return &d, nil
}

func checkUser(in *UserConfig) (*UserConfig, error) {
	u := UserConfig{}
	if in != nil {
		u = *in
	}
	var err error
	if u.AllowedRoleIDs, err = uniqueIDs(".user.allowed_role_ids", u.AllowedRoleIDs); err != nil {
		return nil, err
	}
	if u.AllowedGroupIDs, err = uniqueIDs(".user.allowed_group_ids", u.AllowedGroupIDs); err != nil {
		return nil, err
	}
	return &u, nil
}

func uniqueIDs(path string, in []uuid.UUID) ([]uuid.UUID, error) {
	if len(in) > maxRoleGroupIDs {
		return nil, tcErr(path, "too_many_items", fmt.Sprintf("At most %d ids.", maxRoleGroupIDs))
	}
	seen := make(map[uuid.UUID]bool, len(in))
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if id == uuid.Nil {
			return nil, tcErr(path, "invalid_uuid", "Not a valid id.")
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

func parseTimestamp(s string) (time.Time, error) { return time.Parse(time.RFC3339, s) }

var fieldKey = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

var sortKeyRe = regexp.MustCompile(`^[0-9A-Za-z]+$`)
