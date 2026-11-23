package idempotency

import (
	"crypto/sha256"
	"encoding/binary"
	"sort"
	"strings"
	"unicode/utf8"
)

// RequestHash is sha256 over the method, the route template, the path parameters (sorted) and the RFC 8785 form of the JSON body; headers
// never take part. Every field is tagged and length prefixed, so an absent body, `null`, and a body that is not JSON (raw bytes, the
// documented fallback) all differ and no two field layouts collide. Added by U17 (spec: F00 2.2 middleware behaviour).
func RequestHash(method, routeTemplate string, params map[string]string, body []byte) []byte {
	h := sha256.New()
	w := func(tag byte, b []byte) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(b)))
		h.Write([]byte{tag})
		h.Write(n[:])
		h.Write(b)
	}
	w('m', []byte(strings.ToUpper(method)))
	w('r', []byte(routeTemplate))
	names := make([]string, 0, len(params))
	for k := range params {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		w('k', []byte(k))
		w('v', []byte(params[k]))
	}
	switch c, ok := canonicalJSON(body); {
	case len(strings.TrimSpace(string(body))) == 0:
		w('0', nil)
	case ok && utf8.Valid(body):
		w('j', c)
	default:
		w('b', body)
	}
	return h.Sum(nil)
}
