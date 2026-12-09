package google

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

const (
	oauthEndpoint = "https://oauth2.googleapis.com/token"
	oauthScope    = "https://www.googleapis.com/auth/cloud-translation"
	tokenSkew     = time.Minute
)

type account struct {
	Email string `json:"client_email"`
	Key   string `json:"private_key"`
	ID    string `json:"project_id"`
}

// ServiceAccount is a parsed service-account credential. Its fields are unexported: the key never leaves it.
type ServiceAccount struct {
	email string
	key   *rsa.PrivateKey
	proj  string
}

// ParseServiceAccount reads the JSON key file of a service account. Errors never echo the input.
func ParseServiceAccount(raw []byte) (*ServiceAccount, error) {
	var a account
	if json.Unmarshal(raw, &a) != nil || a.Email == "" {
		return nil, ErrConfig
	}
	blk, _ := pem.Decode([]byte(a.Key))
	if blk == nil {
		return nil, ErrConfig
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	rk, ok := k.(*rsa.PrivateKey)
	if err != nil || !ok {
		return nil, ErrConfig
	}
	return &ServiceAccount{email: a.Email, key: rk, proj: a.ID}, nil
}

// Project is the project_id of the key file, "" when absent.
func (s *ServiceAccount) Project() string { return s.proj }

// Token returns a Token source that exchanges a signed JWT for an access token through doer and caches it until a
// minute before it expires. The token endpoint is fixed; the key file cannot redirect it.
func (s *ServiceAccount) Token(doer Doer, clk clock.Clock) Token {
	if clk == nil {
		clk = clock.System()
	}
	var mu sync.Mutex
	var tok string
	var exp time.Time
	return func(ctx context.Context) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		if tok != "" && clk.Now().Before(exp.Add(-tokenSkew)) {
			return tok, nil
		}
		t, ttl, err := s.exchange(ctx, doer, clk.Now())
		if err != nil {
			return "", err
		}
		tok, exp = t, clk.Now().Add(ttl)
		return tok, nil
	}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *ServiceAccount) assertion(now time.Time) (string, error) {
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{"iss": s.email, "scope": oauthScope, "aud": oauthEndpoint,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	in := b64(hdr) + "." + b64(claims)
	h := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, h[:])
	if err != nil {
		return "", err
	}
	return in + "." + b64(sig), nil
}

func (s *ServiceAccount) exchange(ctx context.Context, doer Doer, now time.Time) (string, time.Duration, error) {
	jwt, err := s.assertion(now)
	if err != nil {
		return "", 0, &Error{Class: providers.ErrAuth}
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {jwt}}
	req, err := http.NewRequestWithContext(ctx, "POST", oauthEndpoint, bytes.NewReader([]byte(form.Encode())))
	if err != nil {
		return "", 0, &Error{Class: providers.ErrAuth}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := doer.Do(req)
	if err != nil {
		return "", 0, &Error{Class: providers.ErrTransient}
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Token string `json:"access_token"`
		TTL   int    `json:"expires_in"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, snippetBytes))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &out) != nil || out.Token == "" || out.TTL <= 0 {
		cls := providers.ErrAuth
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			cls = providers.ErrTransient
		}
		return "", 0, &Error{Class: cls, Status: resp.StatusCode}
	}
	return out.Token, time.Duration(out.TTL) * time.Second, nil
}
