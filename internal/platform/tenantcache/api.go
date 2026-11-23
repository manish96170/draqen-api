package tenantcache

import (
	"crypto/rand"
	"encoding/hex"
	"strings"

	"github.com/google/uuid"
)

// Prefix starts every valid key. ErrorMarker replaces the workspace segment of an error key, so an error key never equals a valid one.
const (
	Prefix      = "t"
	ErrorMarker = "!"
)

// Key is the only way to build a cache key (F00 16.2: "t:<ws>:<kind>:<p1>:<p2>"). It always includes the workspace id and a kind.
//
// Decision (U73, owner confirmation requested): the spec says "panics on nil ws or empty kind (tests), returns error key in prod". A frozen
// signature has no option argument and a global flag is forbidden, so Key is the production form and never panics: for uuid.Nil or an empty
// kind it returns an error key "t:!:<reason>:[<ws>:]<random>". A valid workspace stays in the key, so two companies never share one even if the
// random part repeats. A string cannot guarantee a miss: callers and the cache boundary (U48, U52) must refuse IsErrorKey keys on reads and
// writes. Tests and startup code use MustKey, which panics instead.
//
// Parts: ':' and '%' in kind and parts are escaped as "%3A" and "%25" (escape, not reject), which keeps the encoding injective:
// (ws, k, "a:b") and (ws, k, "a", "b") never collide. Zero parts give "t:<ws>:<kind>"; an empty part is kept ("t:<ws>:<kind>:").
func Key(ws uuid.UUID, kind string, parts ...string) string {
	if ws == uuid.Nil {
		return errorKey("nil_workspace", "")
	}
	if kind == "" {
		return errorKey("empty_kind", ws.String()+":")
	}
	var b strings.Builder
	b.WriteString(Prefix + ":" + ws.String() + ":")
	b.WriteString(escape(kind))
	for _, p := range parts {
		b.WriteByte(':')
		b.WriteString(escape(p))
	}
	return b.String()
}

// MustKey is Key for tests and process start-up: it panics on a nil workspace or an empty kind instead of returning an error key.
func MustKey(ws uuid.UUID, kind string, parts ...string) string {
	k := Key(ws, kind, parts...)
	if IsErrorKey(k) {
		panic("tenantcache: " + k)
	}
	return k
}

// IsErrorKey reports whether k came from Key with an invalid workspace or kind. Callers must not cache under it.
func IsErrorKey(k string) bool { return strings.HasPrefix(k, Prefix+":"+ErrorMarker+":") }

var escaper = strings.NewReplacer("%", "%25", ":", "%3A")

func escape(s string) string { return escaper.Replace(s) }

func errorKey(reason, scope string) string {
	var n [8]byte
	_, _ = rand.Read(n[:]) // never fails since Go 1.24; on failure the reason still keeps the key invalid
	return Prefix + ":" + ErrorMarker + ":" + reason + ":" + scope + hex.EncodeToString(n[:])
}

var (
	_ func(uuid.UUID, string, ...string) string = Key
	_ func(uuid.UUID, string, ...string) string = MustKey
	_ func(string) bool                         = IsErrorKey
)
