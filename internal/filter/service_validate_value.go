package filter

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"time"
	"unicode/utf8"
)

var (
	dayRe      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	durationRe = regexp.MustCompile(`^-?P(?:(\d+)Y)?(?:\d+M)?(?:\d+W)?(?:\d+D)?(?:T(?:\d+H)?(?:\d+M)?(?:\d+S)?)?$`)
)

// comparator checks one operator of a field and its value against the registry entry and the limits.
func (w *walker) comparator(fd Field, op string, v any, p string) {
	if !has(fd.Ops, op) {
		w.add(p, CodeBadOperator, "operator %q is not available for %q", op, fd.Key)
		return
	}
	switch op {
	case "null":
		if _, ok := v.(bool); !ok {
			w.add(p, CodeBadValue, "null takes true or false")
		}
	case "in", "nin":
		w.list(fd, v, p)
	default:
		w.scalar(fd, op, v, p)
	}
}

func (w *walker) list(fd Field, v any, p string) {
	arr, ok := v.([]any)
	if !ok {
		w.add(p, CodeBadShape, "an array is expected")
		return
	}
	limit := MaxInValues
	if fd.Custom {
		limit = MaxInValuesCustom
	}
	if len(arr) > limit {
		w.add(p, CodeTooManyValues, "more than %d values", limit)
		return
	}
	for i, el := range arr {
		w.scalar(fd, "in", el, fmt.Sprintf("%s[%d]", p, i))
	}
}

func (w *walker) scalar(fd Field, op string, v any, p string) {
	switch fd.Type {
	case TNumber:
		w.number(fd, v, p)
	case TBool:
		if _, ok := v.(bool); !ok {
			w.add(p, CodeBadValue, "a boolean is expected")
		}
	case TDate, TDatetime:
		w.date(v, p)
	case TEnum:
		s, ok := v.(string)
		if !ok || !has(fd.Values, s) {
			w.add(p, CodeBadValue, "not one of %v", fd.Values)
		}
	default:
		w.text(fd, v, p)
	}
}

func (w *walker) text(fd Field, v any, p string) {
	s, ok := v.(string)
	if !ok {
		w.add(p, CodeBadValue, "a string is expected")
		return
	}
	if fd.Type == TFTS && utf8.RuneCountInString(s) > MaxSearchLen {
		w.add(p, CodeStringTooLong, "longer than %d characters", MaxSearchLen)
	}
}

func (w *walker) number(fd Field, v any, p string) {
	f, ok := asFloat(v)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		w.add(p, CodeBadValue, "a number is expected")
		return
	}
	if fd.Min != nil && (f < *fd.Min || f > *fd.Max) {
		w.add(p, CodeBadValue, "outside %v..%v", *fd.Min, *fd.Max)
	}
	if fd.Integer && f != math.Trunc(f) {
		w.add(p, CodeBadValue, "an integer is expected")
	}
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// date accepts YYYY-MM-DD, an RFC 3339 datetime or an ISO-8601 duration (F07 4.3, 4.4). Resolution is F07-U03; here the syntax and the
// 100 year cap are checked.
func (w *walker) date(v any, p string) {
	s, ok := v.(string)
	if !ok {
		w.add(p, CodeBadValue, "a date, datetime or duration is expected")
		return
	}
	if m := durationRe.FindStringSubmatch(s); m != nil && s != "P" && s != "-P" && s[len(s)-1] != 'T' {
		if years := atoiOr0(m[1]); years > MaxDurationYears {
			w.add(p, CodeBadDuration, "longer than %d years", MaxDurationYears)
		}
		return
	}
	if len(s) > 0 && (s[0] == 'P' || s[0] == '-') {
		w.add(p, CodeBadDuration, "not an ISO-8601 duration")
		return
	}
	if dayRe.MatchString(s) {
		if _, err := time.Parse(time.DateOnly, s); err != nil {
			w.add(p, CodeBadValue, "not a calendar date")
		}
		return
	}
	if _, err := time.Parse(time.RFC3339, s); err != nil {
		w.add(p, CodeBadValue, "not a date, datetime or duration")
	}
}

func atoiOr0(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
		if n > 1<<20 {
			return n
		}
	}
	return n
}
