package cycles

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
)

var (
	ckey  = []byte("0123456789abcdef0123456789abcdef")
	ckey2 = []byte("fedcba9876543210fedcba9876543210")
)

func ring(t *testing.T, cur []byte, prev ...[]byte) *cursorkey.Ring {
	t.Helper()
	r, err := cursorkey.New(cur, prev...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCursorSealed(t *testing.T) {
	ws, team := uuid.New(), uuid.New()
	c := Cycle{ID: uuid.New(), StartsAt: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)}
	bind := binding(ws, team, OrderStartsDesc)
	r := ring(t, ckey)
	enc := func(rg Sealer, b []byte) string {
		s, err := encodeCursor(rg, c, b)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	tok := enc(r, bind)
	if got, err := decodeCursor(r, tok, bind); err != nil || got.I != c.ID || !got.S.Equal(c.StartsAt) {
		t.Fatalf("roundtrip: %v %+v", err, got)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(tok)
	flip := append([]byte(nil), raw...)
	flip[20] ^= 1
	forged := append(append([]byte(nil), raw[:9]...), []byte(`{"s":"2000-01-01T00:00:00Z","i":"`+uuid.New().String()+`"}`)...)
	forged = append(forged, raw[len(raw)-32:]...)
	oldFormat := append([]byte(`{"s":"2000-01-01T00:00:00Z","i":"`+uuid.New().String()+`"}`), raw[len(raw)-32:]...)
	bad := map[string]string{
		"modified payload":     base64.RawURLEncoding.EncodeToString(flip),
		"re-encoded payload":   base64.RawURLEncoding.EncodeToString(forged),
		"old own-seal format":  base64.RawURLEncoding.EncodeToString(oldFormat),
		"unsigned payload":     base64.RawURLEncoding.EncodeToString(forged[:len(forged)-32]),
		"truncated":            tok[:len(tok)-4],
		"truncated to payload": tok[:20],
		"other workspace":      enc(r, binding(uuid.New(), team, OrderStartsDesc)),
		"other team":           enc(r, binding(ws, uuid.New(), OrderStartsDesc)),
		"other order":          enc(r, binding(ws, team, OrderStartsAsc)),
		"other key":            enc(ring(t, ckey2), bind),
		"not base64":           "!!!",
	}
	for name, s := range bad {
		if _, err := decodeCursor(r, s, bind); !errors.Is(err, ErrBadCursor) {
			t.Errorf("%s: err = %v, want ErrBadCursor", name, err)
		}
	}
}

func TestCursorRotationAndPurpose(t *testing.T) {
	c := Cycle{ID: uuid.New(), StartsAt: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)}
	bind := binding(uuid.New(), uuid.New(), OrderStartsDesc)
	tok, err := encodeCursor(ring(t, ckey), c, bind)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeCursor(ring(t, ckey2, ckey), tok, bind); err != nil || got.I != c.ID {
		t.Fatalf("key kept as previous: %v", err)
	}
	if _, err := decodeCursor(ring(t, ckey2), tok, bind); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("key removed: %v", err)
	}
	other, err := ring(t, ckey).Seal("releases.versions", bind, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeCursor(ring(t, ckey), other, bind); !errors.Is(err, ErrBadCursor) {
		t.Fatalf("cursor of another list: %v", err)
	}
}
