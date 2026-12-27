package filter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

const (
	cursorPurpose = "filter.list"
	maxCursorSize = 512
)

var ErrInvalidCursor = errors.New("filter: invalid cursor")

// Cursor is a sealed keyset position. Data has one value per order column before the id tie-break.
type Cursor struct {
	Order      string
	Data       []any
	FilterHash string
	Now        time.Time
	ID         uuid.UUID
}

type cursorWire struct {
	V  int    `json:"v"`
	O  string `json:"o"`
	D  []any  `json:"d"`
	FH string `json:"fh"`
	N  string `json:"n"`
	ID string `json:"id"`
}

// SealCursor authenticates c for one workspace and filter hash using the platform cursor key ring.
func SealCursor(ring *cursorkey.Ring, workspace uuid.UUID, c Cursor) (string, error) {
	if ring == nil || workspace == uuid.Nil || !validCursor(c) {
		return "", ErrInvalidCursor
	}
	payload, err := json.Marshal(cursorWire{1, c.Order, c.Data, c.FilterHash, c.Now.UTC().Format(time.RFC3339Nano), c.ID.String()})
	if err != nil || len(payload) > maxCursorSize {
		return "", ErrInvalidCursor
	}
	token, err := ring.Seal(cursorPurpose, cursorBind(workspace, c.FilterHash), payload)
	if err != nil || len(token) > maxCursorSize {
		return "", fmt.Errorf("%w: %v", ErrInvalidCursor, err)
	}
	return token, nil
}

// OpenCursor verifies a token before returning its position. The filter hash is part of its MAC binding.
func OpenCursor(ring *cursorkey.Ring, workspace uuid.UUID, filterHash, token string) (Cursor, error) {
	if ring == nil || workspace == uuid.Nil || filterHash == "" || token == "" || len(token) > maxCursorSize {
		return Cursor{}, ErrInvalidCursor
	}
	payload, err := ring.Open(cursorPurpose, cursorBind(workspace, filterHash), token)
	if err != nil || len(payload) > maxCursorSize {
		return Cursor{}, ErrInvalidCursor
	}
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	var w cursorWire
	if dec.Decode(&w) != nil || w.V != 1 || w.FH != filterHash {
		return Cursor{}, ErrInvalidCursor
	}
	if _, err := dec.Token(); err == nil {
		return Cursor{}, ErrInvalidCursor
	}
	now, err := time.Parse(time.RFC3339Nano, w.N)
	id, idErr := uuid.Parse(w.ID)
	c := Cursor{Order: w.O, Data: w.D, FilterHash: w.FH, Now: now, ID: id}
	if err != nil || idErr != nil || !validCursor(c) {
		return Cursor{}, ErrInvalidCursor
	}
	return c, nil
}

func cursorBind(workspace uuid.UUID, filterHash string) []byte {
	return []byte(workspace.String() + "\x00" + filterHash)
}

func validCursor(c Cursor) bool {
	return c.Order != "" && c.FilterHash != "" && !c.Now.IsZero() && c.ID != uuid.Nil && len(c.Data) > 0
}
