package audit

import (
	"fmt"
	"unicode/utf8"
)

const (
	minKeep    = 64 // a string is never cut below this many bytes
	maxShrinks = 200
)

type leaf struct {
	s   string
	set func(string)
}

func leaves(v any, out *[]leaf) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if s, ok := e.(string); ok {
				*out = append(*out, leaf{s, func(n string) { x[k] = n }})
			} else {
				leaves(e, out)
			}
		}
	case []any:
		for i, e := range x {
			if s, ok := e.(string); ok {
				*out = append(*out, leaf{s, func(n string) { x[i] = n }})
			} else {
				leaves(e, out)
			}
		}
	}
}

// shrink brings an oversized value under MaxPayloadBytes by cutting its longest string, again and again, to what the excess requires (never below minKeep
// bytes, on a character boundary) and appending "…[truncated N bytes]". The result is still canonical JSON, so the payload hash stays reproducible, and every
// key and every short value survives. A root object gets "_truncated": true. If no string can give enough, the value becomes the marker object.
func shrink(v any, rawLen int) ([]byte, error) {
	keys := topKeys(v)
	if m, ok := v.(map[string]any); ok {
		if _, has := m["_truncated"]; !has {
			m["_truncated"] = true
		}
	}
	for i := 0; i < maxShrinks; i++ {
		b, err := canonOf(v)
		if err != nil || textSize(b) <= MaxPayloadBytes {
			return b, err
		}
		var ls []leaf
		leaves(v, &ls)
		var big *leaf
		for j := range ls {
			if big == nil || len(ls[j].s) > len(big.s) {
				big = &ls[j]
			}
		}
		if big == nil {
			break
		}
		keep := max(len(big.s)-(textSize(b)-MaxPayloadBytes)-40, minKeep)
		if keep >= len(big.s) {
			break
		}
		for keep > 0 && !utf8.RuneStart(big.s[keep]) {
			keep--
		}
		big.set(fmt.Sprintf("%s…[truncated %d bytes]", big.s[:keep], len(big.s)-keep))
	}
	return canonOf(map[string]any{"_truncated": true, "bytes": int64(rawLen), "keys": keys})
}
