package s3compat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestCredentialsByReference(t *testing.T) {
	s, _, _ := newStore(t, func(c *Config) {
		c.Resolver = func(context.Context, string) (Credentials, error) {
			return Credentials{}, errors.New(fixtureKey("leak"))
		}
	})
	_, err := s.Head(bg, objectstore.Files, "k")
	if err == nil || strings.Contains(err.Error(), "leak") {
		t.Errorf("resolver failure %v", err)
	}
	for _, mod := range []func(*Config){func(c *Config) { c.Resolver = nil }, func(c *Config) { c.CredentialsRef = ""; c.Loader = nil }} {
		cfg := Config{Profile: ProfileMinIO, Endpoint: "https://h.example", CredentialsRef: "r", Resolver: resolver("r"), Objects: s.cfg.Objects}
		mod(&cfg)
		if _, err := New(bg, cfg); ports.KindOf(err) != ports.KindInvalid {
			t.Errorf("want invalid, got %v", err)
		}
	}
	cfg := Config{Profile: ProfileAWS, Region: "eu-west-1", Objects: s.cfg.Objects, Loader: func(context.Context) (aws.Config, error) {
		return aws.Config{Credentials: aws.AnonymousCredentials{}}, nil
	}}
	if _, err := New(bg, cfg); err != nil {
		t.Errorf("default chain: %v", err)
	}
}

func TestStringRedacts(t *testing.T) {
	s, _, _ := newStore(t, nil)
	if strings.Contains(s.String()+s.GoString(), "ref/one") {
		t.Error("string leaks config")
	}
}

func TestGuardBlocksLinkLocalDial(t *testing.T) {
	c := guardedClient(false)
	if _, err := c.Get("http://169.254.169.254/"); err == nil {
		t.Error("link-local dial was allowed")
	}
}

func TestNoRedirectFollowed(t *testing.T) {
	var hits int
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer target.Close()
	src := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer src.Close()
	resp, err := guardedClient(false).Get(src.URL)
	if err != nil || resp.StatusCode != http.StatusFound || hits != 0 {
		t.Errorf("redirect followed: %v %v hits=%d", resp, err, hits)
	}
	_ = resp.Body.Close()
}

func TestMaxPutCeiling(t *testing.T) {
	for _, n := range []int64{-1, MaxPutCeiling + 1} {
		cfg := Config{Profile: ProfileMinIO, Endpoint: "https://h.example", CredentialsRef: "r", Resolver: resolver("r")}
		cfg.Objects.Buckets = map[objectstore.Bucket]string{objectstore.Files: "b"}
		cfg.Objects.MaxPutBytes = n
		if _, err := New(bg, cfg); ports.KindOf(err) != ports.KindInvalid {
			t.Errorf("%d: %v", n, err)
		}
	}
}
