package smart

import (
	"errors"
	"strings"
)

type runFn func(s *state, v Value, f *Filter) (Value, error)

type filterSpec struct {
	min, max int
	prep     func([]Arg) (any, error)
	run      runFn
	typed    bool // keeps the native type, so typed passthrough survives it
}

// filterTable is the closed filter set of F18 8.5. No other name parses.
var filterTable = map[string]filterSpec{
	"default":         {min: 1, max: 1, prep: prepDefault, run: runDefault, typed: true},
	"required":        {run: runRequired, typed: true},
	"upper":           {run: textFilter(strings.ToUpper)},
	"lower":           {run: textFilter(strings.ToLower)},
	"trim":            {run: textFilter(strings.TrimSpace)},
	"truncate":        {min: 1, max: 1, prep: prepTruncate, run: runTruncate},
	"join":            {min: 1, max: 1, prep: prepString, run: runJoin},
	"first":           {run: runFirst, typed: true},
	"last":            {run: runLast, typed: true},
	"size":            {run: runSize},
	"date":            {min: 1, max: 2, prep: prepDate, run: runDate},
	"plus_duration":   {min: 1, max: 1, prep: prepDuration, run: runPlusDuration},
	"urlencode":       {run: runURLEncode},
	"json":            {run: runJSON},
	"slack_escape":    {run: escapeFilter(SinkSlack)},
	"html_escape":     {run: escapeFilter(SinkHTML)},
	"markdown_escape": {run: escapeFilter(SinkMarkdown)},
}

func prepString(a []Arg) (any, error) {
	if a[0].Kind != ArgString {
		return nil, errors.New("argument must be a string")
	}
	return a[0].Str, nil
}

func prepDefault(a []Arg) (any, error) {
	switch a[0].Kind {
	case ArgString:
		return Str(a[0].Str), nil
	case ArgBool:
		return Bool(a[0].Bool), nil
	case ArgNumber:
		if a[0].IsInt {
			return Int(a[0].Int), nil
		}
		return Float(a[0].Num), nil
	}
	return nil, errors.New("bad default")
}

// runDefault replaces a missing or empty value by the literal, which is customer_safe.
func runDefault(_ *state, v Value, f *Filter) (Value, error) {
	if v.empty() {
		return f.prep.(Value), nil
	}
	return v, nil
}

func runRequired(s *state, v Value, _ *Filter) (Value, error) {
	if v.empty() {
		return v, &Error{Code: CodeMissing, Path: PathString(s.cur.Path), Detail: "required value is missing"}
	}
	return v, nil
}

// textFilter lifts a string function: a missing value stays missing, anything else is rendered raw first.
func textFilter(fn func(string) string) runFn {
	return func(_ *state, v Value, _ *Filter) (Value, error) {
		if v.Kind == KMissing {
			return v, nil
		}
		return derive(v, Str(fn(v.raw()))), nil
	}
}
