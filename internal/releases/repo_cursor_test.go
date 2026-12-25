package releases_test

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/cursorkey"
	"github.com/manish96170/draqen-api/internal/releases"
)

var (
	keyA = []byte("0123456789abcdef0123456789abcdef")
	keyB = []byte("fedcba9876543210fedcba9876543210")
)

func ringOf(t *testing.T, cur []byte, prev ...[]byte) *cursorkey.Ring {
	t.Helper()
	r, err := cursorkey.New(cur, prev...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// forgeCursor swaps the payload of a ring token (version, 8 byte key id, payload, 32 byte MAC) and keeps the old key id and MAC.
func forgeCursor(tok string, payload []byte) string {
	b, _ := base64.RawURLEncoding.DecodeString(tok)
	out := append(append([]byte(nil), b[:9]...), payload...)
	return base64.RawURLEncoding.EncodeToString(append(out, b[len(b)-32:]...))
}

func TestCursorSealRejectsEveryTamper(t *testing.T) {
	ws, other := uuid.New(), uuid.New()
	id := uuid.New()
	ring := ringOf(t, keyA)
	bind := releases.BindingForTest(ws, "versions", "t1")
	tok, err := releases.EncodeCursorForTest(ring, "versions", "k1", id, bind)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := releases.DecodeCursorForTest(ring, "versions", tok, bind); err != nil || c != "k1" {
		t.Fatalf("round trip: %q %v", c, err)
	}
	if c, err := releases.DecodeCursorForTest(ring, "versions", "", bind); err != nil || c != "" {
		t.Fatalf("empty: %v", err)
	}
	flip := []byte(tok)
	flip[20] ^= 1
	oldHMAC := base64.RawURLEncoding.EncodeToString(append([]byte(`{"k":"k1","i":"`+id.String()+`"}`), make([]byte, 32)...))
	cases := map[string]struct {
		ring *cursorkey.Ring
		list string
		tok  string
		bind []byte
	}{
		"altered":         {ring, "versions", string(flip), bind},
		"truncated":       {ring, "versions", tok[:len(tok)-4], bind},
		"short":           {ring, "versions", tok[:10], bind},
		"garbage":         {ring, "versions", "!!!", bind},
		"old format":      {ring, "versions", oldHMAC, bind},
		"re-encoded":      {ring, "versions", forgeCursor(tok, []byte(`{"k":"zzz","i":"`+id.String()+`"}`)), bind},
		"cross-list":      {ring, "versions", tok, releases.BindingForTest(ws, "issues", "t1")},
		"cross-purpose":   {ring, "issues", tok, bind},
		"cross-scope":     {ring, "versions", tok, releases.BindingForTest(ws, "versions", "t2")},
		"cross-workspace": {ring, "versions", tok, releases.BindingForTest(other, "versions", "t1")},
		"other key":       {ringOf(t, keyB), "versions", tok, bind},
	}
	for n, c := range cases {
		if _, err := releases.DecodeCursorForTest(c.ring, c.list, c.tok, c.bind); !errors.Is(err, releases.ErrBadCursor) {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestCursorSurvivesKeyRotationUntilTheOldKeyIsRemoved(t *testing.T) {
	id := uuid.New()
	bind := releases.BindingForTest(uuid.New(), "versions")
	tok, err := releases.EncodeCursorForTest(ringOf(t, keyA), "versions", "k1", id, bind)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := releases.DecodeCursorForTest(ringOf(t, keyB, keyA), "versions", tok, bind); err != nil || c != "k1" {
		t.Fatalf("after rotation, old key kept as previous: %q %v", c, err)
	}
	if _, err := releases.DecodeCursorForTest(ringOf(t, keyB), "versions", tok, bind); !errors.Is(err, releases.ErrBadCursor) {
		t.Fatalf("after the old key is removed: %v", err)
	}
}
