package filter

import (
	"bytes"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

const (
	cursorPurpose = "filter.list"
	maxCursorSize = 512
	// CursorTTL limits replay of a sealed list position.
	CursorTTL = 24 * time.Hour
)

var ErrInvalidCursor = errors.New("filter: invalid cursor")

// CursorBinding is the complete caller-visible query context authenticated with a cursor.
type CursorBinding struct {
	Workspace  uuid.UUID
	Entity     Entity
	Order      OrderSQL
	Direction  Direction
	ViewerID   uuid.UUID
	ViewID     uuid.UUID
	FilterHash string
}

// Cursor is a sealed keyset position. Data has one value per order column before the id tie-break.
type Cursor struct {
	Order      string
	Data       []any
	FilterHash string
	Now        time.Time
	IssuedAt   time.Time
	ID         uuid.UUID
	direction  Direction
	opened     bool
}

type cursorWire struct {
	V  int    `json:"v"`
	O  string `json:"o"`
	D  []any  `json:"d"`
	FH string `json:"fh"`
	N  string `json:"n"`
	I  string `json:"i"`
	ID string `json:"id"`
}

// SealCursor seals c with the current system clock.
func SealCursor(ring *cursorkey.Ring, b CursorBinding, c Cursor) (string, error) {
	return SealCursorAt(ring, b, c, clock.System().Now())
}

// SealCursorAt seals c for exactly b. now is injected for deterministic tests and callers with a request clock.
func SealCursorAt(ring *cursorkey.Ring, b CursorBinding, c Cursor, now time.Time) (string, error) {
	if ring == nil || !validBinding(b) || !normalizeCursor(&c, b.Order) || now.IsZero() {
		return "", ErrInvalidCursor
	}
	c.Order, c.FilterHash, c.IssuedAt = b.Order.ID, b.FilterHash, now.UTC()
	payload, err := json.Marshal(cursorWire{1, c.Order, c.Data, c.FilterHash, c.Now.UTC().Format(time.RFC3339Nano), c.IssuedAt.Format(time.RFC3339Nano), c.ID.String()})
	if err != nil || len(payload) > maxCursorSize {
		return "", ErrInvalidCursor
	}
	token, err := ring.Seal(cursorPurpose, cursorBind(b), payload)
	if err != nil || len(token) > maxCursorSize {
		return "", ErrInvalidCursor
	}
	return token, nil
}

// OpenCursor verifies a cursor with the current system clock before it may reach Keyset.
func OpenCursor(ring *cursorkey.Ring, b CursorBinding, token string) (Cursor, error) {
	return OpenCursorAt(ring, b, token, clock.System().Now())
}

// OpenCursorAt verifies the authenticated query context, decodes every position using b's registry codecs, and enforces CursorTTL.
func OpenCursorAt(ring *cursorkey.Ring, b CursorBinding, token string, now time.Time) (Cursor, error) {
	if ring == nil || !validBinding(b) || token == "" || len(token) > maxCursorSize || now.IsZero() {
		return Cursor{}, ErrInvalidCursor
	}
	payload, err := ring.Open(cursorPurpose, cursorBind(b), token)
	if err != nil || len(payload) > maxCursorSize {
		return Cursor{}, ErrInvalidCursor
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	var w cursorWire
	if dec.Decode(&w) != nil || w.V != 1 || w.O != b.Order.ID || w.FH != b.FilterHash || extraJSON(dec) {
		return Cursor{}, ErrInvalidCursor
	}
	pinned, err := time.Parse(time.RFC3339Nano, w.N)
	issued, issuedErr := time.Parse(time.RFC3339Nano, w.I)
	id, idErr := uuid.Parse(w.ID)
	c := Cursor{Order: w.O, Data: w.D, FilterHash: w.FH, Now: pinned, IssuedAt: issued, ID: id, direction: b.Direction}
	if err != nil || issuedErr != nil || idErr != nil || issued.After(now) || now.Sub(issued) > CursorTTL || !normalizeCursor(&c, b.Order) {
		return Cursor{}, ErrInvalidCursor
	}
	c.opened = true
	return c, nil
}

func extraJSON(dec *json.Decoder) bool { _, err := dec.Token(); return err == nil }
