package s3compat

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/adapters/awssdk"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/conformance"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

var bg = context.Background()

type tbLike interface {
	Helper()
	Cleanup(func())
	Fatalf(format string, args ...any)
}

// fixtureKey assembles a secret-like value at run time so no key-shaped literal sits in the repository.
func fixtureKey(p string) string { return p + "-" + "fixture" }

func resolver(ref string) Resolver {
	return func(_ context.Context, got string) (Credentials, error) {
		if got != ref {
			return Credentials{}, ports.Invalid("x", "x", "ref")
		}
		return Credentials{AccessKeyID: fixtureKey("id"), SecretAccessKey: fixtureKey("sk")}, nil
	}
}

func newStore(t tbLike, mod func(*Config)) (*Store, *s3Server, *clock.FakeClock) {
	t.Helper()
	srv := &s3Server{objs: map[string]*s3obj{}, lockOn: true}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	clk := clock.Fake(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC))
	cfg := Config{Profile: ProfileMinIO, Endpoint: ts.URL, AllowHTTP: true, Region: "us-east-1", CredentialsRef: "ref/one", Resolver: resolver("ref/one"), Clock: clk,
		Presign: "auto", Objects: awssdk.S3Config{Buckets: map[objectstore.Bucket]string{objectstore.Files: "files-real", objectstore.Audit: "audit-real"},
			LockBuckets: []objectstore.Bucket{objectstore.Audit}}}
	if mod != nil {
		mod(&cfg)
	}
	s, err := New(bg, cfg)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return s, srv, clk
}

// TestObjectStoreConformance runs the I49 suite through the real SDK against the in-process S3 stand-in, for each presign mode.
func TestObjectStoreConformance(t *testing.T) {
	for _, mode := range []string{"auto", "put", "proxy"} {
		t.Run(mode, func(t *testing.T) {
			conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
				s, _, clk := newStore(t, func(c *Config) {
					c.Presign = mode
					c.Proxy = func(objectstore.Bucket, string, time.Duration, objectstore.Constraints) (string, error) {
						return "https://app.invalid/upload/t", nil
					}
				})
				return conformance.ObjectStoreSubject{Store: s, Bucket: objectstore.Files, LockBucket: objectstore.Audit, Now: clk.Now, Advance: clk.Advance}
			})
		})
	}
}

func TestConformanceWithoutLock(t *testing.T) {
	conformance.RunObjectStore(t, func(t conformance.T) conformance.ObjectStoreSubject {
		s, _, clk := newStore(t, func(c *Config) { c.Objects.LockBuckets = nil })
		return conformance.ObjectStoreSubject{Store: s, Now: clk.Now, Advance: clk.Advance}
	})
}

func TestCapsFollowProfileAndMode(t *testing.T) {
	cases := []struct {
		p       Profile
		mode    string
		lock    bool
		wantErr bool
	}{
		{ProfileMinIO, "post", true, false}, {ProfileMinIO, "bogus", true, true},
		{ProfileFloci, "post", true, true}, {ProfileFloci, "auto", true, false},
		{ProfileR2, "auto", true, true}, {ProfileR2, "auto", false, false}, {ProfileOCI, "proxy", false, false},
	}
	for _, c := range cases {
		cfg := Config{Profile: c.p, Endpoint: "https://h.example", Region: "us-east-1", CredentialsRef: "r", Resolver: resolver("r"), Presign: c.mode}
		cfg.Objects.Buckets = map[objectstore.Bucket]string{objectstore.Files: "b", objectstore.Audit: "a"}
		if c.lock {
			cfg.Objects.LockBuckets = []objectstore.Bucket{objectstore.Audit}
		}
		if _, err := New(bg, cfg); (err != nil) != c.wantErr {
			t.Errorf("%v %s lock=%v: %v", c.p, c.mode, c.lock, err)
		}
	}
	s, _, _ := newStore(t, func(c *Config) { c.Presign = "put" })
	if s.Caps().Has(objectstore.CapPresignPost) || !s.Caps().Has(objectstore.CapPresignPut) || !s.Caps().Has(objectstore.CapObjectLock) || s.Provider() != "s3compat" {
		t.Errorf("caps %v", s.Caps())
	}
	s, _, _ = newStore(t, nil)
	if !s.Caps().Has(objectstore.CapPresignPost) {
		t.Errorf("minio auto should report post: %v", s.Caps())
	}
}
