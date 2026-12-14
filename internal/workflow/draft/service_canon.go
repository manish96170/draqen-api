package draft

import (
	"bytes"
	"encoding/json"
	"math/big"
	"sort"
	"strings"
)

// canonicalJSON is a lossless canonical form for the replay key: object members sorted, arrays in order, numbers exact (no float conversion).
func canonicalJSON(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return string(raw), nil
	}
	var b strings.Builder
	if err := writeCanon(&b, v); err != nil {
		return "", err
	}
	return b.String(), nil
}

func writeCanon(b *strings.Builder, v any) error {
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
			if err := writeCanon(b, x[k]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeCanon(b, e); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case json.Number:
		n, err := normNumber(string(x))
		if err != nil {
			return err
		}
		b.WriteString(n)
	default:
		q, _ := json.Marshal(x)
		b.Write(q)
	}
	return nil
}

// maxNumberLen bounds a numeric token; longer ones are rejected so canonicalization stays cheap.
const maxNumberLen = 4096

// normNumber returns [-]digits "e" exponent: value = digits * 10^exponent, digits without leading or trailing zeros, exponent a decimal big
// integer (no fixed-width arithmetic, so no overflow). Every zero is "0". Equal values share one form whatever their lexical shape and
// different values never do; the sign is always kept.
func normNumber(s string) (string, error) {
	if len(s) > maxNumberLen {
		return "", opErr(CodeNumberRange, "/args", "a number longer than %d characters", maxNumberLen)
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	mant, exp := s, new(big.Int)
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		if _, ok := exp.SetString(strings.TrimPrefix(s[i+1:], "+"), 10); !ok {
			return "", opErr(CodeNumberRange, "/args", "malformed number exponent")
		}
		mant = s[:i]
	}
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		exp.Sub(exp, big.NewInt(int64(len(mant)-i-1)))
		mant = mant[:i] + mant[i+1:]
	}
	mant = strings.TrimLeft(mant, "0")
	if mant == "" {
		return "0", nil
	}
	t := strings.TrimRight(mant, "0")
	exp.Add(exp, big.NewInt(int64(len(mant)-len(t))))
	out := t + "e" + exp.String()
	if neg {
		out = "-" + out
	}
	return out, nil
}
