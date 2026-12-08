package smart

import (
	"errors"
	"strings"
	"unicode/utf8"
)

func prepTruncate(a []Arg) (any, error) {
	if a[0].Kind != ArgNumber || !a[0].IsInt || a[0].Int < 0 || a[0].Int > MaxOutputBytes {
		return nil, errors.New("argument must be an integer from 0 to 65536")
	}
	return int(a[0].Int), nil
}

// runTruncate keeps the first N characters (runes), without an ellipsis.
func runTruncate(_ *state, v Value, f *Filter) (Value, error) {
	if v.Kind == KMissing {
		return v, nil
	}
	s, n := v.raw(), f.prep.(int)
	i := 0
	for ; n > 0 && i < len(s); n-- {
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return derive(v, Str(s[:i])), nil
}

func runJoin(_ *state, v Value, f *Filter) (Value, error) {
	if v.Kind != KList {
		return v, nil
	}
	sep := f.prep.(string)
	size := len(sep) * len(v.L)
	parts := make([]string, len(v.L))
	for i, e := range v.L {
		parts[i] = e.raw()
		if size += len(parts[i]); size > MaxInputBytes {
			return v, errAt(CodeLimit, 0, "joined list larger than %d bytes", MaxInputBytes)
		}
	}
	return derive(v, Str(strings.Join(parts, sep))), nil
}

func runFirst(_ *state, v Value, _ *Filter) (Value, error) { return pick(v, 0) }
func runLast(_ *state, v Value, _ *Filter) (Value, error)  { return pick(v, len(v.L)-1) }

// pick returns one list element (with the list's taint), or the value itself when it is not a list.
func pick(v Value, i int) (Value, error) {
	if v.Kind != KList {
		return v, nil
	}
	if i < 0 || i >= len(v.L) {
		return Value{Taint: taintOf(v)}, nil
	}
	e := v.L[i]
	e.Taint = max(e.Taint, v.Taint)
	return e, nil
}

func runSize(_ *state, v Value, _ *Filter) (Value, error) {
	switch v.Kind {
	case KMissing:
		return v, nil
	case KList:
		return derive(v, Int(int64(len(v.L)))), nil
	case KObject:
		return derive(v, Int(int64(len(v.O)))), nil
	}
	return derive(v, Int(int64(utf8.RuneCountInString(v.raw())))), nil
}
