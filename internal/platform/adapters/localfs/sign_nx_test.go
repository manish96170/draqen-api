package localfs

import (
	"crypto/rand"
	"net/http"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestUploadCreateOnlyClaim(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	for _, nx := range []bool{false, true} {
		s, _, _ := newStore(t, func(c *Config) { c.SigningKey, c.BaseURL, c.UploadCreateOnly = key, base, nx })
		up, err := s.PresignUpload(bg, objectstore.Files, "k", time.Minute, objectstore.Constraints{MaxBytes: 10})
		if err != nil {
			t.Fatal(err)
		}
		tok := tokenOf(up.URL)
		if w := do(s, "PUT", tok, "", "one"); w.Code != 204 {
			t.Fatalf("first upload %d", w.Code)
		}
		w := do(s, "PUT", tok, "", "two")
		want, body := 204, "two"
		if nx {
			want, body = http.StatusConflict, "one"
		}
		if w.Code != want || getS(t, s, "k") != body {
			t.Fatalf("nx=%v: second upload %d, body %q", nx, w.Code, getS(t, s, "k"))
		}
	}
}
