// Package tenantcache builds tenant-scoped cache keys (F00 section 16.2, multi-company-deployment.md sections 4.1 row 9 and 9, test N4).
//
// Owner feature: F00. Signatures frozen by U73 (follow-up of the U42 review, M01); consumed by U48 (tenant KMS and cache keys) and by the
// cachekeylint of U52, which rejects cache keys not built here. A change to a signature needs a PR to the F00 owners. No cloud types (ADR-014).
//
// Rules: every key starts with the workspace id, so a cache can never serve one company's entry to another (N4: no hit across companies).
// Epoch invalidation: a cache whose entry depends on the placement epoch (multi-company-deployment.md section 4.2) passes the epoch as a part,
// for example strconv.FormatInt(p.Epoch, 10); a moved company then gets new keys and the old entries are never read. There is no global
// state and no mode switch: the tests-versus-production behaviour is two functions, MustKey (panics) and Key (error key).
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
