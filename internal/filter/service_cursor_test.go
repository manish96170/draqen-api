package filter

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

func TestCursorSealsPositionAndBinding(t *testing.T) {
	ring, err := cursorkey.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	ws := uuid.New()
	c := Cursor{Order: "due_date", Data: []any{"2026-12-27"}, FilterHash: "deadbeef", Now: time.Now().UTC(), ID: uuid.New()}
	token, err := SealCursor(ring, ws, c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenCursor(ring, ws, c.FilterHash, token)
	if err != nil || got.Order != c.Order || got.ID != c.ID || got.Data[0] != c.Data[0] {
		t.Fatalf("open = %#v, %v", got, err)
	}
	if _, err := OpenCursor(ring, uuid.New(), c.FilterHash, token); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("workspace mismatch: %v", err)
	}
	if _, err := OpenCursor(ring, ws, "other", token); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("filter mismatch: %v", err)
	}
}

func TestCursorRejectsTamperingAndMissingKey(t *testing.T) {
	ring, _ := cursorkey.New(make([]byte, 32))
	c := Cursor{Order: "updated_at", Data: []any{"2026-12-27T00:00:00Z"}, FilterHash: "h", Now: time.Now(), ID: uuid.New()}
	ws := uuid.New()
	token, _ := SealCursor(ring, ws, c)
	last := byte('A')
	if token[len(token)-1] == last {
		last = 'B'
	}
	bad := token[:len(token)-1] + string(last)
	if _, err := OpenCursor(ring, ws, "h", bad); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("tampering: %v", err)
	}
	if _, err := SealCursor(nil, uuid.New(), c); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("missing key: %v", err)
	}
}
