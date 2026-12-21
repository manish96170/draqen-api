package cursorkey

import (
	"bytes"
	"encoding/base64"
	"testing"
)

// A raw base64url token whose last character carries unused bits has several spellings of the same bytes; only one may verify.
func TestNonCanonicalTrailingBitsAreRejected(t *testing.T) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	r, _ := New(rootKey("a"))
	for _, n := range []int{0, 1, 2, 3, 4, 5} {
		payload := bytes.Repeat([]byte("p"), n)
		tok, _ := r.Seal("cycles", []byte("b"), payload)
		rem := (1 + KeyIDSize + n + 32) % 3
		last := tok[len(tok)-1]
		alts := 0
		for i := 0; i < len(alphabet); i++ {
			c := alphabet[i]
			if c == last {
				continue
			}
			alt := tok[:len(tok)-1] + string(c)
			dec, err := base64.RawURLEncoding.DecodeString(alt)
			orig, _ := base64.RawURLEncoding.DecodeString(tok)
			if err != nil || !bytes.Equal(dec, orig) {
				continue
			}
			alts++
			if _, err := r.Open("cycles", []byte("b"), alt); err == nil {
				t.Fatalf("payload %d (rem %d): alternative spelling verified", n, rem)
			}
		}
		if rem != 0 && alts == 0 {
			t.Fatalf("payload %d (rem %d): no alternative spelling found, test is vacuous", n, rem)
		}
	}
}
