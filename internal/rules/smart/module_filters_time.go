package smart

import (
	"errors"
	"strings"
	"time"
	_ "time/tzdata" // zone names resolve the same on every host
)

type dateSpec struct {
	toks []dateTok
	loc  *time.Location // nil: the zone of the Env
}

func prepDate(a []Arg) (any, error) {
	if a[0].Kind != ArgString || len(a) == 2 && a[1].Kind != ArgString {
		return nil, errors.New("arguments must be strings")
	}
	spec := dateSpec{toks: compileDate(a[0].Str)}
	if len(a) == 2 {
		loc, err := time.LoadLocation(a[1].Str)
		if err != nil || a[1].Str == "" {
			return nil, errors.New("unknown time zone")
		}
		spec.loc = loc
	}
	return spec, nil
}

// toTime accepts a time value or an RFC 3339 / calendar date string.
func toTime(v Value) (time.Time, bool) {
	if v.Kind == KTime {
		return v.T, true
	}
	if v.Kind != KString {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, strings.TrimSpace(v.S)); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func runDate(s *state, v Value, f *Filter) (Value, error) {
	if v.Kind == KMissing {
		return v, nil
	}
	t, ok := toTime(v)
	if !ok {
		s.warn(WarnType, "date: value is not a time")
		return Value{Taint: taintOf(v)}, nil
	}
	spec := f.prep.(dateSpec)
	loc := spec.loc
	if loc == nil {
		loc = s.env.zone()
	}
	return derive(v, Str(formatDate(t.In(loc), spec.toks))), nil
}

func runPlusDuration(s *state, v Value, f *Filter) (Value, error) {
	if v.Kind == KMissing {
		return v, nil
	}
	t, ok := toTime(v)
	if !ok {
		s.warn(WarnType, "plus_duration: value is not a time")
		return Value{Taint: taintOf(v)}, nil
	}
	return derive(v, Time(f.prep.(duration).addTo(t))), nil
}
