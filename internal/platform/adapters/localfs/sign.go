package localfs

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

const (
	opGet     = "get"
	opPut     = "put"
	macDomain = "draqen-localfs-url-v1\n"
)

// claims is the signed payload of a URL token: what may be done, to which object, until when.
type claims struct {
	Op     string `json:"o"`
	Bucket string `json:"b"`
	Key    string `json:"k"`
	Exp    int64  `json:"e"`
	Max    int64  `json:"m,omitempty"`
	CT     string `json:"c,omitempty"`
	SHA    string `json:"h,omitempty"`
	NX     bool   `json:"n,omitempty"`
}

var enc = base64.RawURLEncoding.Strict() // strict: one canonical text per token, no ignored trailing bits

func (s *Store) mac(payload string) []byte {
	h := hmac.New(sha256.New, s.cfg.SigningKey)
	h.Write([]byte(macDomain + payload))
	return h.Sum(nil)
}

// url returns BaseURL/<payload>.<mac>. The token is a bearer credential and shows the key: never log it.
func (s *Store) url(c claims) string {
	j, _ := json.Marshal(c)
	p := enc.EncodeToString(j)
	return strings.TrimRight(s.cfg.BaseURL, "/") + "/" + p + "." + enc.EncodeToString(s.mac(p))
}

// verify checks the signature (constant time), the operation and the expiry of a token.
func (s *Store) verify(tok, op string) (claims, error) {
	deny := perr(ports.KindDenied, "Verify", "invalid or expired token")
	p, sig, ok := strings.Cut(tok, ".")
	got, err := enc.DecodeString(sig)
	if !ok || err != nil || len(s.cfg.SigningKey) == 0 || !hmac.Equal(got, s.mac(p)) {
		return claims{}, deny
	}
	j, err := enc.DecodeString(p)
	var c claims
	if err != nil || json.Unmarshal(j, &c) != nil || c.Op != op || c.Exp <= s.clk.Now().Unix() {
		return claims{}, deny
	}
	if objectstore.ValidateBucket(objectstore.Bucket(c.Bucket)) != nil || objectstore.ValidateKey(c.Key) != nil {
		return claims{}, deny
	}
	return c, nil
}

func (s *Store) signable(op string) error {
	if len(s.cfg.SigningKey) == 0 {
		return ports.Unsupported("objectstore", op, "signing key and base URL are not configured")
	}
	return nil
}

// PresignGet returns a signed URL served by Handler. Ranges and versions are not part of the URL (KindUnsupported).
func (s *Store) PresignGet(ctx context.Context, b objectstore.Bucket, key string, ttl time.Duration, o objectstore.GetOpts) (string, error) {
	if err := s.check(ctx, "PresignGet", b, key); err != nil {
		return "", err
	}
	if err := s.signable("PresignGet"); err != nil {
		return "", err
	}
	if o.VersionID != "" || o.Range != nil {
		return "", ports.Unsupported("objectstore", "PresignGet", "version or range in a signed URL")
	}
	if err := objectstore.ValidateTTL(ttl); err != nil {
		return "", err
	}
	return s.url(claims{Op: opGet, Bucket: string(b), Key: key, Exp: s.clk.Now().Add(ttl).Unix()}), nil
}

// PresignUpload returns a PUT-PROXY upload: the browser PUTs to Handler, which enforces MaxBytes, ContentType and SHA256 itself.
func (s *Store) PresignUpload(ctx context.Context, b objectstore.Bucket, key string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error) {
	if err := s.check(ctx, "PresignUpload", b, key); err != nil {
		return objectstore.Upload{}, err
	}
	if err := s.signable("PresignUpload"); err != nil {
		return objectstore.Upload{}, err
	}
	if err := objectstore.ValidateTTL(ttl); err != nil {
		return objectstore.Upload{}, err
	}
	if err := objectstore.ValidateConstraints(c); err != nil {
		return objectstore.Upload{}, err
	}
	u := objectstore.Upload{Method: objectstore.MethodPutProxy, Fields: map[string]string{}, Headers: map[string]string{}}
	if c.ContentType != "" {
		u.Headers["Content-Type"] = c.ContentType
	}
	u.URL = s.url(claims{Op: opPut, Bucket: string(b), Key: key, Exp: s.clk.Now().Add(ttl).Unix(), Max: c.MaxBytes, CT: c.ContentType, SHA: c.SHA256, NX: s.cfg.UploadCreateOnly})
	return u, nil
}
