package google_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/google"
)

func keyFile(t *testing.T) ([]byte, *rsa.PublicKey) {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(k)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	raw, _ := json.Marshal(map[string]string{"client_email": "sa@proj-1.example", "private_key": pemKey, "project_id": "proj-1"})
	return raw, &k.PublicKey
}

func tokenHandler(t *testing.T, pub *rsa.PublicKey, status int, n *int) handler {
	return func(w http.ResponseWriter, r *http.Request, c call) {
		*n++
		form, _ := url.ParseQuery(string(c.Body))
		parts := strings.Split(form.Get("assertion"), ".")
		if r.Method != "POST" || form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || len(parts) != 3 {
			t.Errorf("bad token request %v", form)
		} else {
			sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
			h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
			if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, h[:], sig); err != nil {
				t.Errorf("signature: %v", err)
			}
			cl, _ := base64.RawURLEncoding.DecodeString(parts[1])
			if !strings.Contains(string(cl), `"aud":"https://oauth2.googleapis.com/token"`) {
				t.Errorf("claims %s", cl)
			}
		}
		reply(w, status, `{"access_token":"`+fixtureToken+`","expires_in":3600}`)
	}
}

func TestServiceAccountTokenCachedAndRefreshed(t *testing.T) {
	raw, pub := keyFile(t)
	sa, err := google.ParseServiceAccount(raw)
	if err != nil || sa.Project() != "proj-1" {
		t.Fatal(err)
	}
	n := 0
	_, d := newRig(t, tokenHandler(t, pub, 200, &n), nil)
	clk := clock.Fake(t0)
	tok := sa.Token(d, clk)
	for i := 0; i < 3; i++ {
		if v, err := tok(t.Context()); err != nil || v != fixtureToken {
			t.Fatalf("%q %v", v, err)
		}
	}
	if n != 1 || d.hosts[0] != "oauth2.googleapis.com" {
		t.Fatalf("exchanges %d hosts %v", n, d.hosts)
	}
	clk.Advance(2 * time.Hour)
	if _, err := tok(t.Context()); err != nil || n != 2 {
		t.Fatalf("no refresh after expiry: %d %v", n, err)
	}
}

func TestServiceAccountTokenErrors(t *testing.T) {
	raw, pub := keyFile(t)
	sa, _ := google.ParseServiceAccount(raw)
	for st, want := range map[int]providers.Class{400: providers.ClassAuth, 401: providers.ClassAuth, 503: providers.ClassTransient} {
		n := 0
		_, d := newRig(t, tokenHandler(t, pub, st, &n), nil)
		_, err := sa.Token(d, clock.Fake(t0))(t.Context())
		if providers.Classify(err) != want || strings.Contains(err.Error(), fixtureToken) {
			t.Errorf("%d: %v", st, err)
		}
	}
	_, err := sa.Token(failDoer{errors.New("x")}, nil)(context.Background())
	if providers.Classify(err) != providers.ClassTransient {
		t.Fatal(err)
	}
}

func TestParseServiceAccountRejectsWithoutEcho(t *testing.T) {
	marker := "marker-" + fixtureToken
	for _, in := range []string{``, `{}`, `{"client_email":"a","private_key":"` + marker + `"}`,
		`{"client_email":"a","private_key":"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"}`} {
		_, err := google.ParseServiceAccount([]byte(in))
		if !errors.Is(err, google.ErrConfig) || strings.Contains(err.Error(), marker) {
			t.Errorf("%q: %v", in, err)
		}
	}
}
