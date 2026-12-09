package s3compat

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestPostPolicySignatureAndConditions(t *testing.T) {
	s, _, clk := newStore(t, func(c *Config) {
		c.Endpoint = "https://objects.example:9000"
		c.Profile = ProfileMinIO
		c.AllowHTTP = false
	})
	sum := sha256.Sum256([]byte("x"))
	up, err := s.PresignUpload(bg, objectstore.Files, "u/k", time.Hour, objectstore.Constraints{MaxBytes: 99, ContentType: "image/png", SHA256: hex.EncodeToString(sum[:])})
	if err != nil || up.Method != objectstore.MethodPost || up.URL != "https://objects.example:9000/files-real" || !up.VerifyAfter {
		t.Fatalf("%+v %v", up, err)
	}
	// independent re-derivation of the SigV4 key
	d := clk.Now().Format("20060102")
	k := []byte("AWS4" + fixtureKey("sk"))
	for _, p := range []string{d, "us-east-1", "s3", "aws4_request"} {
		m := hmac.New(sha256.New, k)
		m.Write([]byte(p))
		k = m.Sum(nil)
	}
	m := hmac.New(sha256.New, k)
	m.Write([]byte(up.Fields["policy"]))
	if hex.EncodeToString(m.Sum(nil)) != up.Fields["x-amz-signature"] {
		t.Error("signature mismatch")
	}
	raw, _ := base64.StdEncoding.DecodeString(up.Fields["policy"])
	var doc struct {
		Expiration string
		Conditions []any
	}
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Expiration != "2026-12-08T10:00:00.000Z" {
		t.Fatalf("%v %s", err, raw)
	}
	for _, want := range []string{`"content-length-range",1,99`, `"bucket":"files-real"`, `"key":"u/k"`, `"Content-Type":"image/png"`, `"x-amz-checksum-sha256"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("policy lacks %s: %s", want, raw)
		}
	}
	if !strings.HasPrefix(up.Fields["x-amz-credential"], fixtureKey("id")+"/20261208/us-east-1/s3/aws4_request") || strings.Contains(string(raw), fixtureKey("sk")) {
		t.Errorf("credential scope %v", up.Fields)
	}
}

func TestVirtualHostedPostURLAndLimits(t *testing.T) {
	s, _, _ := newStore(t, func(c *Config) { c.Profile, c.Endpoint, c.AllowHTTP = ProfileAWS, "", false; c.Region = "eu-west-1" })
	up, err := s.PresignUpload(bg, objectstore.Files, "k", time.Minute, objectstore.Constraints{MaxBytes: 1})
	if err != nil || up.URL != "https://files-real.s3.eu-west-1.amazonaws.com/" || up.VerifyAfter {
		t.Errorf("%+v %v", up, err)
	}
	_, err = s.PresignUpload(bg, objectstore.Files, "k", time.Minute, objectstore.Constraints{MaxBytes: 6 << 30})
	if ports.KindOf(err) != ports.KindLimit {
		t.Errorf("max bytes: %v", err)
	}
}

func TestProxyNeedsRoute(t *testing.T) {
	s, _, _ := newStore(t, func(c *Config) { c.Presign = "proxy" })
	if _, err := s.PresignUpload(bg, objectstore.Files, "k", time.Minute, objectstore.Constraints{MaxBytes: 1}); ports.KindOf(err) != ports.KindUnsupported {
		t.Errorf("%v", err)
	}
}
