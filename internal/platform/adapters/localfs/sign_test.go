package localfs

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const base = "https://files.example.test/dl"

func signed(t *testing.T) (*Store, *clock.FakeClock) {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	s, clk, _ := newStore(t, func(c *Config) { c.SigningKey, c.BaseURL = key, base })
	return s, clk
}

func tokenOf(u string) string { return strings.TrimPrefix(u, base+"/") }

func do(s *Store, method, tok, ct string, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/"+tok, strings.NewReader(body))
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestSignedDownload(t *testing.T) {
	s, clk := signed(t)
	putS(t, s, "a b/ü", "payload", objectstore.PutOpts{ContentType: "text/html"})
	u, err := s.PresignGet(bg, objectstore.Files, "a b/ü", time.Minute, objectstore.GetOpts{})
	if err != nil || !strings.HasPrefix(u, base+"/") {
		t.Fatalf("%q %v", u, err)
	}
	w := do(s, "GET", tokenOf(u), "", "")
	h := w.Header()
	if w.Code != 200 || w.Body.String() != "payload" || h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Disposition") != "attachment" {
		t.Fatalf("%d %q %v", w.Code, w.Body.String(), h)
	}
	if w := do(s, "HEAD", tokenOf(u), "", ""); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatalf("head %d", w.Code)
	}
	if w := do(s, "PUT", tokenOf(u), "", "x"); w.Code != http.StatusForbidden {
		t.Fatalf("a download token must not upload: %d", w.Code)
	}
	clk.Advance(time.Minute + time.Second)
	if w := do(s, "GET", tokenOf(u), "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("expired: %d", w.Code)
	}
}

func TestTamperedTokensAreForbidden(t *testing.T) {
	s, _ := signed(t)
	putS(t, s, "k", "v", objectstore.PutOpts{})
	u, _ := s.PresignGet(bg, objectstore.Files, "k", time.Hour, objectstore.GetOpts{})
	tok := tokenOf(u)
	p, sig, _ := strings.Cut(tok, ".")
	other, _ := s.PresignGet(bg, objectstore.Files, "other", time.Hour, objectstore.GetOpts{})
	op, _, _ := strings.Cut(tokenOf(other), ".")
	for name, bad := range map[string]string{"payload swap": op + "." + sig, "sig flip": p + "." + sig[:len(sig)-1] + "A", "no sig": p, "empty": "", "dots": "..", "junk": "a.b"} {
		if name == "sig flip" && sig[len(sig)-1] == 'A' {
			bad = p + "." + sig[:len(sig)-1] + "B"
		}
		if w := do(s, "GET", bad, "", ""); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	s2, _ := signed(t)
	if w := do(s2, "GET", tok, "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("token of another key: %d", w.Code)
	}
}

func TestSignedUploadEnforcesConstraints(t *testing.T) {
	s, _ := signed(t)
	sum := sha256.Sum256([]byte("hello"))
	c := objectstore.Constraints{MaxBytes: 5, ContentType: "text/plain", SHA256: hex.EncodeToString(sum[:])}
	up, err := s.PresignUpload(bg, objectstore.Files, "up", time.Minute, c)
	if err != nil || up.Method != objectstore.MethodPutProxy || up.VerifyAfter || up.Headers["Content-Type"] != "text/plain" {
		t.Fatalf("%+v %v", up, err)
	}
	tok := tokenOf(up.URL)
	for name, tc := range map[string]struct {
		ct, body string
		code     int
	}{"wrong type": {"image/png", "hello", 400}, "too big": {"text/plain", "hello!", 413}, "wrong sha": {"text/plain", "world", 400}} {
		if w := do(s, "PUT", tok, tc.ct, tc.body); w.Code != tc.code {
			t.Errorf("%s: %d", name, w.Code)
		}
		if _, err := s.Head(bg, objectstore.Files, "up"); ports.KindOf(err) != ports.KindNotFound {
			t.Fatalf("%s stored data", name)
		}
	}
	if w := do(s, "PUT", tok, "text/plain", "hello"); w.Code != 204 {
		t.Fatalf("%d", w.Code)
	}
	if getS(t, s, "up") != "hello" {
		t.Fatal("not stored")
	}
	if w := do(s, "GET", tok, "", ""); w.Code != http.StatusForbidden {
		t.Fatalf("upload token must not download: %d", w.Code)
	}
}

func TestPresignRulesAndConfig(t *testing.T) {
	s, _ := signed(t)
	for _, ttl := range []time.Duration{0, -1, objectstore.MaxPresignTTL + 1} {
		if _, err := s.PresignGet(bg, objectstore.Files, "k", ttl, objectstore.GetOpts{}); ports.KindOf(err) != ports.KindInvalid {
			t.Errorf("ttl %v: %v", ttl, err)
		}
	}
	if _, err := s.PresignGet(bg, objectstore.Files, "../k", time.Minute, objectstore.GetOpts{}); ports.KindOf(err) != ports.KindInvalid {
		t.Error("bad key")
	}
	if _, err := s.PresignGet(bg, objectstore.Files, "k", time.Minute, objectstore.GetOpts{Range: &objectstore.Range{}}); ports.KindOf(err) != ports.KindUnsupported {
		t.Error("range")
	}
	if _, err := s.PresignUpload(bg, objectstore.Files, "k", time.Minute, objectstore.Constraints{}); ports.KindOf(err) != ports.KindInvalid {
		t.Error("constraints")
	}
	plain, _, _ := newStore(t)
	if _, err := plain.PresignGet(bg, objectstore.Files, "k", time.Minute, objectstore.GetOpts{}); ports.KindOf(err) != ports.KindUnsupported {
		t.Error("unsigned store presigned")
	}
	if w := do(plain, "GET", "a.b", "", ""); w.Code != http.StatusForbidden {
		t.Errorf("unsigned store served %d", w.Code)
	}
	for name, c := range map[string]Config{"short key": {SigningKey: []byte("short"), BaseURL: base}, "no url": {SigningKey: make([]byte, 32)}, "bad scheme": {SigningKey: make([]byte, 32), BaseURL: "ftp://x"}, "query": {SigningKey: make([]byte, 32), BaseURL: base + "?a=b"}} {
		c.Root = t.TempDir() + "/r"
		if _, err := New(c, clock.Fake(t0)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
