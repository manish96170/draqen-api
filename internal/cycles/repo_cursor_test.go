package cycles

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

var ckey = []byte("0123456789abcdef0123456789abcdef")

func TestCursorSealed(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	c := Cycle{ID: uuid.New(), StartsAt: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)}
	bind := binding(ws, team, OrderStartsDesc)
	tok := encodeCursor(ckey, c, bind)
	if got, err := decodeCursor(ckey, tok, bind); err != nil || got.I != c.ID || !got.S.Equal(c.StartsAt) {
		t.Fatalf("roundtrip: %v %+v", err, got)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(tok)
	flip := append([]byte(nil), raw...)
	flip[5] ^= 1
	forged := append([]byte(`{"s":"2000-01-01T00:00:00Z","i":"`+uuid.New().String()+`"}`), raw[len(raw)-32:]...)
	bad := map[string]string{
		"modified payload":     base64.RawURLEncoding.EncodeToString(flip),
		"re-encoded payload":   base64.RawURLEncoding.EncodeToString(forged),
		"unsigned payload":     base64.RawURLEncoding.EncodeToString(forged[:len(forged)-32]),
		"truncated":            tok[:len(tok)-4],
		"truncated to payload": tok[:20],
		"other workspace":      encodeCursor(ckey, c, binding(uuid.New(), team, OrderStartsDesc)),
		"other team":           encodeCursor(ckey, c, binding(ws, uuid.New(), OrderStartsDesc)),
		"other order":          encodeCursor(ckey, c, binding(ws, team, OrderStartsAsc)),
		"other key":            encodeCursor([]byte("fedcba9876543210fedcba9876543210"), c, bind),
		"not base64":           "!!!",
	}
	for name, s := range bad {
		if _, err := decodeCursor(ckey, s, bind); !errors.Is(err, ErrBadCursor) {
			t.Errorf("%s: err = %v, want ErrBadCursor", name, err)
		}
	}
}
