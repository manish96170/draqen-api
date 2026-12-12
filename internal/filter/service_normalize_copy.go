package filter

import (
	"encoding/json"
)

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func canonicalAny(v any) []byte { return Canonical(AST{"v": v})[5:] }

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = copyVal(v)
	}
	return out
}

func copyList(l []any) []any {
	out := make([]any, len(l))
	for i, v := range l {
		out[i] = copyVal(v)
	}
	return out
}

// copyVal deep-copies a decoded JSON value; every number becomes float64 so equal values compare and print equal.
func copyVal(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return copyMap(t)
	case []any:
		return copyList(t)
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out
	case int:
		return float64(t)
	case int32:
		return float64(t)
	case int64:
		return float64(t)
	case float32:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	}
	return v
}
