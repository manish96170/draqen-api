package filter

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	numRe   = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	shortRe = regexp.MustCompile(`^([+-]?)(\d+)(mo|m|h|d|w|y)$`)
	uuidRe  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// isoDurRe has the shape of filter.durationRe plus an optional +; the 100 year cap is checked separately.
	isoDurRe = regexp.MustCompile(`^[+-]?P(?:(\d+)Y)?(?:\d+M)?(?:\d+W)?(?:\d+D)?(?:T(?:\d+H)?(?:\d+M)?(?:\d+S)?)?$`)
	units    = map[string]string{"mo": "P%sM", "m": "PT%sM", "h": "PT%sH", "d": "P%sD", "w": "P%sW", "y": "P%sY"}
)

var relDay = map[string]string{"today": "P0D", "tomorrow": "P1D", "yesterday": "-P1D"}

// convert turns the text of one value into the JSON value of field f, or a diagnostic whose span the caller fills in.
func convert(f Field, raw string) (any, *Diag) {
	switch f.Type {
	case TNumber:
		return convNumber(f, raw)
	case TBool:
		switch strings.ToLower(raw) {
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		d := qdiag(QLUnknownValue, 0, 0, "expected true or false", "field", f.Key).withHint("true or false")
		return nil, &d
	case TDate, TDatetime:
		return convDate(raw)
	case TEnum:
		return convEnum(f, raw)
	}
	return raw, nil
}

func convNumber(f Field, raw string) (any, *Diag) {
	if v, ok := priorityNames[strings.ToLower(raw)]; ok && f.Key == "priority" {
		return float64(v), nil
	}
	n, err := strconv.ParseFloat(raw, 64)
	if !numRe.MatchString(raw) || err != nil || f.Integer && n != float64(int64(n)) || f.Min != nil && (n < *f.Min || n > *f.Max) {
		hint := "a number"
		if f.Min != nil {
			hint = "a number from " + numText(*f.Min) + " to " + numText(*f.Max)
		}
		d := qdiag(QLBadNumber, 0, 0, "not a valid number for "+f.Key, "field", f.Key).withHint(hint)
		if f.Key == "priority" {
			hint += " or one of: urgent, high, medium, low, none"
			d = d.withHint(hint).suggest(0, 0, nearest(raw, []string{"urgent", "high", "medium", "low", "none"}, 3)...)
		}
		return nil, &d
	}
	return n, nil
}

// convDate accepts YYYY-MM-DD, an RFC 3339 datetime, today/yesterday/tomorrow, a short duration (-2w, +3d) or an ISO-8601 duration;
// relative forms are stored as ISO durations (F07 4.4).
func convDate(raw string) (any, *Diag) {
	if v, ok := relDay[strings.ToLower(raw)]; ok {
		return v, nil
	}
	if m := shortRe.FindStringSubmatch(raw); m != nil {
		return signed(m[1], strings.Replace(units[m[3]], "%s", m[2], 1), m[3] == "y", m[2])
	}
	if isoDurRe.MatchString(raw) && !strings.HasSuffix(raw, "T") && !strings.HasSuffix(raw, "P") {
		iso := strings.TrimLeft(raw, "+-")
		years := 0
		if m := isoDurRe.FindStringSubmatch(iso); m[1] != "" {
			years = atoiOr0(m[1])
		}
		return signed(raw[:len(raw)-len(iso)], iso, years > 0, strconv.Itoa(years))
	}
	if len(raw) > 0 && (raw[0] == 'P' || raw[0] == '-' || raw[0] == '+') && !dayRe.MatchString(raw) {
		d := qdiag(QLBadDuration, 0, 0, "not a valid duration").withHint("an ISO-8601 duration such as -P2W or a short one such as -2w")
		return nil, &d
	}
	if dayRe.MatchString(raw) {
		if _, err := time.Parse(time.DateOnly, raw); err == nil {
			return raw, nil
		}
	} else if _, err := time.Parse(time.RFC3339, raw); err == nil {
		return raw, nil
	}
	d := qdiag(QLBadDate, 0, 0, "not a date").withHint("YYYY-MM-DD or a relative value such as -2w")
	return nil, &d
}

// signed applies the sign of a duration and the 100 year cap of F07 4.4 (years is the count of years when yearsPart is set).
func signed(sign, iso string, yearsPart bool, years string) (any, *Diag) {
	if len(years) > 9 || yearsPart && atoiOr0(years) > MaxDurationYears {
		d := qdiag(QLBadDuration, 0, 0, "longer than 100 years").withHint("durations are at most 100 years")
		return nil, &d
	}
	if sign == "-" {
		return "-" + iso, nil
	}
	return iso, nil
}

func convEnum(f Field, raw string) (any, *Diag) {
	for _, v := range f.Values {
		if strings.EqualFold(v, raw) {
			return v, nil
		}
	}
	d := qdiag(QLUnknownValue, 0, 0, "unknown value "+raw+" for "+f.Key, "field", f.Key, "value", raw).withHint("one of: " + strings.Join(f.Values, ", "))
	d = d.suggest(0, 0, nearest(raw, f.Values, 3)...)
	return nil, &d
}
