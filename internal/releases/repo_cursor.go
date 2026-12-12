package releases

import (
	"encoding/base64"
	"encoding/json"

	"github.com/google/uuid"
)

// cursor is the opaque keyset position: the last row's (sort_key, id). T names the list so a token is not replayed on the other one.
type cursor struct {
	K string    `json:"k"`
	I uuid.UUID `json:"i"`
	T string    `json:"t"`
}

func encodeCursor(key string, id uuid.UUID, list string) string {
	b, _ := json.Marshal(cursor{K: key, I: id, T: list})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s, list string) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, ErrBadCursor
	}
	var c cursor
	if json.Unmarshal(b, &c) != nil || c.T != list || c.I == uuid.Nil {
		return nil, ErrBadCursor
	}
	return &c, nil
}

// pageSize applies the default and the bounds of the contract (first 1..250).
func pageSize(first int) (int, error) {
	if first == 0 {
		return DefaultPageSize, nil
	}
	if first < 1 || first > MaxPageSize {
		return 0, ErrBadQuery
	}
	return first, nil
}
