package smart

import (
	"strconv"
	"time"
)

// Kind is the native type of a Value. The zero Kind is a missing value.
type Kind uint8

// Kinds of a Value.
const (
	KMissing Kind = iota
	KString
	KInt
	KFloat
	KBool
	KUUID
	KTime
	KList
	KObject
)

// Taint is the audience class of a leaf (F18 8.5): CustomerSafe may reach external sinks, Internal may not.
type Taint uint8

// Taint values; the higher one wins when values combine.
const (
	CustomerSafe Taint = iota
	Internal
)

// Value is a typed leaf, list or object returned by a Provider or produced by a filter. It carries its taint.
type Value struct {
	Kind   Kind
	S      string
	I      int64
	F      float64
	B      bool
	T      time.Time
	L      []Value
	O      map[string]Value
	Taint  Taint
	escFor Sink // set only by the escape filters: S is already escaped for this sink
}

// Constructors. UUID falls back to a string when s is not a canonical UUID, so a typed UUID is always well formed.
func Str(s string) Value              { return Value{Kind: KString, S: s} }
func Int(n int64) Value               { return Value{Kind: KInt, I: n} }
func Float(f float64) Value           { return Value{Kind: KFloat, F: f} }
func Bool(b bool) Value               { return Value{Kind: KBool, B: b} }
func Time(t time.Time) Value          { return Value{Kind: KTime, T: t.UTC()} }
func List(v ...Value) Value           { return Value{Kind: KList, L: v} }
func Object(m map[string]Value) Value { return Value{Kind: KObject, O: m} }
func UUID(s string) Value {
	if !isUUID(s) {
		return Str(s)
	}
	return Value{Kind: KUUID, S: s}
}

// WithTaint returns v marked with taint t (never lowers an existing taint).
func (v Value) WithTaint(t Taint) Value {
	v.Taint = max(v.Taint, t)
	return v
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !isDigit(c) && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// empty is the "missing" test of default and required: missing, an empty string or an empty list.
func (v Value) empty() bool {
	return v.Kind == KMissing || v.Kind == KString && v.S == "" || v.Kind == KList && len(v.L) == 0
}

// raw is the unescaped text of a scalar (lists join with ", ", objects are empty).
func (v Value) raw() string {
	switch v.Kind {
	case KString, KUUID:
		return v.S
	case KInt:
		return strconv.FormatInt(v.I, 10)
	case KFloat:
		return strconv.FormatFloat(v.F, 'g', -1, 64)
	case KBool:
		return strconv.FormatBool(v.B)
	case KTime:
		return v.T.UTC().Format(time.RFC3339)
	case KList:
		out := ""
		for i, e := range v.L {
			if i > 0 {
				out += ", "
			}
			out += e.raw()
			if len(out) > MaxInputBytes {
				break
			}
		}
		return out
	}
	return ""
}

// taintOf is the highest taint in the value tree. Trees are bounded by validate.
func taintOf(v Value) Taint {
	t := v.Taint
	for _, e := range v.L {
		t = max(t, taintOf(e))
	}
	for _, e := range v.O {
		t = max(t, taintOf(e))
	}
	return t
}

// derive builds a value computed from v: it keeps the highest taint of v.
func derive(v, nv Value) Value {
	nv.Taint = max(nv.Taint, taintOf(v))
	return nv
}

// validate bounds a provider value: depth, node count and total bytes (an input bomb never reaches a filter).
func validate(v Value) error {
	nodes, bytes := 0, 0
	var walk func(Value, int) error
	walk = func(x Value, depth int) error {
		if nodes++; nodes > MaxValueNodes || depth > MaxValueDepth {
			return errAt(CodeLimit, 0, "value nested deeper than %d or larger than %d nodes", MaxValueDepth, MaxValueNodes)
		}
		if bytes += len(x.S); bytes > MaxInputBytes {
			return errAt(CodeLimit, 0, "value larger than %d bytes", MaxInputBytes)
		}
		for _, e := range x.L {
			if err := walk(e, depth+1); err != nil {
				return err
			}
		}
		for _, e := range x.O {
			if err := walk(e, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(v, 0)
}
