package draft

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

// canonicalJSON is a lossless canonical form for the replay key: object members sorted, arrays in order, numbers exact (no float conversion).
func canonicalJSON(raw []byte) string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return string(raw)
	}
	var b strings.Builder
	writeCanon(&b, v)
	return b.String()
}

func writeCanon(b *strings.Builder, v any) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			q, _ := json.Marshal(k)
			b.Write(q)
			b.WriteByte(':')
			writeCanon(b, x[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCanon(b, e)
		}
		b.WriteByte(']')
	case json.Number:
		b.WriteString(normNumber(string(x)))
	default:
		q, _ := json.Marshal(x)
		b.Write(q)
	}
}

// normNumber returns sign + significant digits + "e" + exponent (value = digits * 10^exp, trailing zeros removed); every zero is "0".
// Equal values share one form whatever their lexical shape (1, 1.0, 1e0, +1 is not JSON), and different values never do.
func normNumber(s string) string {
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	mant, exp := s, int64(0)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.ParseInt(strings.TrimPrefix(s[i+1:], "+"), 10, 64)
		if err != nil {
			return "raw:" + s
		}
		mant, exp = s[:i], e
	}
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		exp -= int64(len(mant) - i - 1)
		mant = mant[:i] + mant[i+1:]
	}
	mant = strings.TrimLeft(mant, "0")
	if mant == "" {
		return "0"
	}
	t := strings.TrimRight(mant, "0")
	exp += int64(len(mant) - len(t))
	out := t + "e" + strconv.FormatInt(exp, 10)
	if neg {
		out = "-" + out
	}
	return out
}
