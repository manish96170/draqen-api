package releases_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/releases"
)

var ck = []byte("0123456789abcdef0123456789abcdef")

func TestCursorSealRejectsEveryTamper(t *testing.T) {
	ws, other := uuid.New(), uuid.New()
	id := uuid.New()
	bind := releases.BindingForTest(ws, "versions", "t1")
	tok := releases.EncodeCursorForTest(ck, "k1", id, bind)
	if c, err := releases.DecodeCursorForTest(ck, tok, bind); err != nil || c != "k1" {
		t.Fatalf("round trip: %q %v", c, err)
	}
	if c, err := releases.DecodeCursorForTest(ck, "", bind); err != nil || c != "" {
		t.Fatalf("empty: %v", err)
	}
	flip := []byte(tok)
	flip[3] ^= 1
	cases := map[string]struct {
		key  []byte
		tok  string
		bind []byte
	}{
		"altered":         {ck, string(flip), bind},
		"truncated":       {ck, tok[:len(tok)-4], bind},
		"short":           {ck, tok[:10], bind},
		"garbage":         {ck, "!!!", bind},
		"re-encoded":      {ck, releases.ForgedCursorForTest(tok, "zzz", id), bind},
		"cross-list":      {ck, tok, releases.BindingForTest(ws, "issues", "t1")},
		"cross-scope":     {ck, tok, releases.BindingForTest(ws, "versions", "t2")},
		"cross-workspace": {ck, tok, releases.BindingForTest(other, "versions", "t1")},
		"other key":       {[]byte("fedcba9876543210fedcba9876543210"), tok, bind},
	}
	for n, c := range cases {
		if _, err := releases.DecodeCursorForTest(c.key, c.tok, c.bind); err == nil {
			t.Errorf("%s accepted", n)
		}
	}
}
