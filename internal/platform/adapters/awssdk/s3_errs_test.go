package awssdk

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		status int
		code   string
		kind   ports.Kind
	}{
		{404, "NoSuchKey", ports.KindNotFound}, {412, "PreconditionFailed", ports.KindConflict}, {403, "AccessDenied", ports.KindDenied},
		{403, "ExpiredToken", ports.KindDenied}, {400, "InvalidArgument", ports.KindInvalid}, {404, "NoSuchBucket", ports.KindInvalid},
		{503, "SlowDown", ports.KindUnavailable}, {500, "InternalError", ports.KindUnavailable}, {409, "ConditionalRequestConflict", ports.KindUnavailable},
		{413, "EntityTooLarge", ports.KindLimit}, {502, "", ports.KindUnavailable}, {418, "Teapot", ports.KindInvalid},
	}
	for _, c := range cases {
		a, srv, _ := newS3Test(t, S3Config{})
		srv.failCode, srv.failName = c.status, c.code
		_, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{})
		if ports.KindOf(err) != c.kind {
			t.Errorf("%d %s: kind %q, want %q (%v)", c.status, c.code, ports.KindOf(err), c.kind, err)
		}
		if err != nil && (strings.Contains(err.Error(), "secret-message") || strings.Contains(err.Error(), "files-real")) {
			t.Errorf("error leaks provider text: %v", err)
		}
		if c.kind.Transient() != (ports.KindOf(err) == ports.KindUnavailable) {
			t.Errorf("transient flag %v", c.kind)
		}
	}
}

func TestHeadErrorsAndDeleteDenied(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{})
	srv.failCode, srv.failName = http.StatusForbidden, "AccessDenied"
	_, err := a.Head(ctx, objectstore.Files, "k")
	wantKind(t, err, ports.KindDenied)
	wantKind(t, a.Delete(ctx, objectstore.Files, "k"), ports.KindDenied)
	_, _, err = a.List(ctx, objectstore.Files, "", "", 1)
	wantKind(t, err, ports.KindDenied)
}

func TestContextCancelled(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{})
	c, cancel := context.WithCancel(ctx)
	cancel()
	_, err := a.Put(c, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{})
	if ports.KindOf(err) != ports.KindTimeout || !errors.Is(err, context.Canceled) || len(srv.reqs) != 0 {
		t.Fatalf("%v %d", err, len(srv.reqs))
	}
	_, _, err = a.Get(c, objectstore.Files, "k", objectstore.GetOpts{})
	wantKind(t, err, ports.KindTimeout)
	_, _, err = a.List(c, objectstore.Files, "", "", 1)
	wantKind(t, err, ports.KindTimeout)
}

func TestProbe(t *testing.T) {
	a, srv, _ := newS3Test(t, lockCfg())
	if err := a.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	srv.lockOn = false
	wantKind(t, a.Probe(ctx), ports.KindInvalid)
	srv.failCode, srv.failName = http.StatusForbidden, "AccessDenied"
	err := a.Probe(ctx)
	wantKind(t, err, ports.KindDenied)
	if err := ports.ProbeWithin(ctx, a); ports.KindOf(err) != ports.KindDenied {
		t.Errorf("ProbeWithin %v", err)
	}
}

func TestPresign(t *testing.T) {
	a, _, _ := newS3Test(t, S3Config{})
	_, err := a.PresignGet(ctx, objectstore.Files, "d/k", 0, objectstore.GetOpts{})
	wantKind(t, err, ports.KindInvalid)
	u, err := a.PresignGet(ctx, objectstore.Files, "d/k", 60e9, objectstore.GetOpts{})
	if err != nil || !strings.Contains(u, "/files-real/d/k") || !strings.Contains(u, "X-Amz-Expires=60") {
		t.Fatalf("%q %v", u, err)
	}
	up, err := a.PresignUpload(ctx, objectstore.Files, "d/k", 60e9, objectstore.Constraints{MaxBytes: 10, ContentType: "image/png"})
	if err != nil || up.Method != objectstore.MethodPut || !up.VerifyAfter || up.Headers["content-type"] != "image/png" {
		t.Fatalf("%+v %v", up, err)
	}
	_, err = a.PresignUpload(ctx, objectstore.Files, "d/k", 60e9, objectstore.Constraints{})
	wantKind(t, err, ports.KindInvalid)
}

func TestNewS3AndRedaction(t *testing.T) {
	a, _, _ := newS3Test(t, S3Config{})
	if _, err := NewS3(nil, nil, nil, S3Config{}); err == nil {
		t.Error("nil client accepted")
	}
	if _, err := NewS3(a.c, nil, a.clk, S3Config{Buckets: a.cfg.Buckets, LockMode: "X"}); err == nil {
		t.Error("bad lock mode accepted")
	}
	if _, err := NewS3(a.c, nil, a.clk, S3Config{Buckets: a.cfg.Buckets, LockBuckets: []objectstore.Bucket{objectstore.Mail}}); err == nil {
		t.Error("unmapped lock bucket accepted")
	}
	np, _ := NewS3(a.c, nil, a.clk, S3Config{Buckets: a.cfg.Buckets})
	_, err := np.PresignGet(ctx, objectstore.Files, "k", 60e9, objectstore.GetOpts{})
	wantKind(t, err, ports.KindUnsupported)
	if np.Caps().Has(objectstore.CapPresignPut) || a.Provider() != "aws" || strings.Contains(a.String()+np.GoString(), "files-real") {
		t.Error("caps, provider or redaction")
	}
	var _ objectstore.Store = a
}
