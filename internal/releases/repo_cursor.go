package releases

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

// MinCursorKey is the shortest accepted cursor signing key in bytes.
const MinCursorKey = 32

// cursor is the keyset position: the last row's (sort_key, id). It is sealed (payload, then HMAC-SHA256 over the binding and the payload) and
// bound to the workspace, the list and the query it was issued for, so a client can neither edit it nor replay it elsewhere. No expiry.
type cursor struct {
	K string    `json:"k"`
	I uuid.UUID `json:"i"`
}

// binding names everything a token is valid for; parts are joined with a separator that cannot occur in ids or enums, free text is length-prefixed.
func binding(ws uuid.UUID, list string, parts ...string) []byte {
	var b strings.Builder
	b.WriteString(ws.String() + "|" + list)
	for _, p := range parts {
		b.WriteString("|")
		b.WriteString(p)
	}
	return []byte(b.String())
}

func mac(key, payload, bind []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(bind)
	h.Write([]byte{0})
	h.Write(payload)
	return h.Sum(nil)
}

func encodeCursor(key []byte, sortKey string, id uuid.UUID, bind []byte) string {
	p, _ := json.Marshal(cursor{K: sortKey, I: id})
	return base64.RawURLEncoding.EncodeToString(append(p, mac(key, p, bind)...))
}

func decodeCursor(key []byte, s string, bind []byte) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) <= sha256.Size {
		return nil, ErrBadCursor
	}
	p, sum := b[:len(b)-sha256.Size], b[len(b)-sha256.Size:]
	if !hmac.Equal(sum, mac(key, p, bind)) {
		return nil, ErrBadCursor
	}
	var c cursor
	if json.Unmarshal(p, &c) != nil || c.I == uuid.Nil {
		return nil, ErrBadCursor
	}
	return &c, nil
}

// pageSize applies the default and the bounds of the contract (hard ceiling 1..MaxPageSize; the page cap setting is checked by the service).
func pageSize(first int) (int, error) {
	if first == 0 {
		return DefaultPageSize, nil
	}
	if first < 1 || first > MaxPageSize {
		return 0, ErrBadQuery
	}
	return first, nil
}
