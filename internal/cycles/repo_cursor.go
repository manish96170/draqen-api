package cycles

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// cursorPurpose names the list in the sealed token: a cursor of another list never opens here.
const cursorPurpose = "cycles.list"

// Sealer signs and opens list cursors (*cursorkey.Ring). The token carries the id of the key that signed it, so the server key can rotate.
type Sealer interface {
	Seal(purpose string, bind, payload []byte) (string, error)
	Open(purpose string, bind []byte, token string) ([]byte, error)
}

// cursor is the keyset position: the last row's (starts_at, id). It is sealed by the ring and bound to the workspace, team and order it was
// issued for, so a client can neither edit it nor replay it elsewhere. The format has no expiry.
type cursor struct {
	S time.Time `json:"s"`
	I uuid.UUID `json:"i"`
}

func binding(ws, team uuid.UUID, o Order) []byte {
	return []byte(ws.String() + "|" + team.String() + "|" + string(o))
}

func encodeCursor(s Sealer, c Cycle, bind []byte) (string, error) {
	p, _ := json.Marshal(cursor{S: c.StartsAt.UTC(), I: c.ID})
	return s.Seal(cursorPurpose, bind, p)
}

func decodeCursor(s Sealer, tok string, bind []byte) (*cursor, error) {
	if tok == "" {
		return nil, nil
	}
	p, err := s.Open(cursorPurpose, bind, tok)
	if err != nil {
		return nil, ErrBadCursor
	}
	var c cursor
	if json.Unmarshal(p, &c) != nil || c.I == uuid.Nil {
		return nil, ErrBadCursor
	}
	return &c, nil
}
