package releases

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

// Sealer signs and opens list cursors (*cursorkey.Ring). The token carries the id of the key that signed it, so the server key can rotate.
type Sealer interface {
	Seal(purpose string, bind, payload []byte) (string, error)
	Open(purpose string, bind []byte, token string) ([]byte, error)
}

// cursor is the keyset position: the last row's (sort_key, id). It is sealed by the ring (one purpose per list) and bound to the workspace, the
// list and the query it was issued for, so a client can neither edit it nor replay it elsewhere. No expiry.
type cursor struct {
	K string    `json:"k"`
	I uuid.UUID `json:"i"`
}

// purpose is the ring purpose of a list: a cursor of one list never opens on the other.
func purpose(list string) string { return "releases." + list }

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

func encodeCursor(s Sealer, list, sortKey string, id uuid.UUID, bind []byte) (string, error) {
	p, _ := json.Marshal(cursor{K: sortKey, I: id})
	return s.Seal(purpose(list), bind, p)
}

func decodeCursor(s Sealer, list, tok string, bind []byte) (*cursor, error) {
	if tok == "" {
		return nil, nil
	}
	p, err := s.Open(purpose(list), bind, tok)
	if err != nil {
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
