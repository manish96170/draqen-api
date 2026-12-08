package awssdk

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestObjectLockRetentionAndOverwriteDelete(t *testing.T) {
	a, srv, clk := newS3Test(t, lockCfg())
	until := clk.Now().Add(365 * 24 * time.Hour)
	info, err := a.Put(ctx, objectstore.Audit, "anchor/1", strings.NewReader("x"), objectstore.PutOpts{IfNoneMatch: true, RetainUntil: until})
	if err != nil || !info.RetainUntil.Equal(until) {
		t.Fatalf("%+v %v", info, err)
	}
	h := srv.reqs[len(srv.reqs)-1]
	if h.Get("X-Amz-Object-Lock-Mode") != "COMPLIANCE" || h.Get("X-Amz-Object-Lock-Retain-Until-Date") == "" {
		t.Errorf("lock headers %v", h)
	}
	if hi, err := a.Head(ctx, objectstore.Audit, "anchor/1"); err != nil || !hi.RetainUntil.Equal(until) {
		t.Fatalf("head %+v %v", hi, err)
	}
	_, err = a.Put(ctx, objectstore.Audit, "anchor/1", strings.NewReader("y"), objectstore.PutOpts{})
	wantKind(t, err, ports.KindConflict)
	wantKind(t, a.Delete(ctx, objectstore.Audit, "anchor/1"), ports.KindConflict)
	clk.Advance(366 * 24 * time.Hour)
	if err := a.Delete(ctx, objectstore.Audit, "anchor/1"); err != nil {
		t.Errorf("delete after retention: %v", err)
	}
}

func TestObjectLockRules(t *testing.T) {
	a, _, clk := newS3Test(t, lockCfg())
	future := clk.Now().Add(time.Hour)
	_, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{RetainUntil: future})
	wantKind(t, err, ports.KindUnsupported)
	_, err = a.Put(ctx, objectstore.Audit, "k", strings.NewReader("x"), objectstore.PutOpts{RetainUntil: clk.Now()})
	wantKind(t, err, ports.KindInvalid)
	if !a.Caps().Has(objectstore.CapObjectLock) || !a.Caps().Has(objectstore.CapConditionalPut) {
		t.Errorf("caps %v", a.Caps())
	}
	plain, _, _ := newS3Test(t, S3Config{})
	if plain.Caps().Has(objectstore.CapObjectLock) || plain.Caps().Has(objectstore.CapVersioning) {
		t.Error("lock reported without lock buckets")
	}
}

func TestSSEAndLimits(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{KMSKeyID: "key-1", MaxPutBytes: 4})
	if _, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("abcd"), objectstore.PutOpts{SSE: "aws:kms"}); err != nil {
		t.Fatal(err)
	}
	h := srv.reqs[len(srv.reqs)-1]
	if h.Get("X-Amz-Server-Side-Encryption") != "aws:kms" || h.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id") != "key-1" {
		t.Errorf("sse headers %v", h)
	}
	_, err := a.Put(ctx, objectstore.Files, "k2", strings.NewReader("abcde"), objectstore.PutOpts{})
	wantKind(t, err, ports.KindLimit)
	_, err = a.Put(ctx, objectstore.Files, "k3", strings.NewReader("a"), objectstore.PutOpts{SSE: "bogus"})
	wantKind(t, err, ports.KindInvalid)
	r := &countingReader{}
	_, err = a.Put(ctx, objectstore.Files, "k4", r, objectstore.PutOpts{})
	wantKind(t, err, ports.KindLimit)
	if r.n > 4+1+8192 {
		t.Errorf("read %d bytes of an endless reader", r.n)
	}
}

type countingReader struct{ n int }

func (c *countingReader) Read(p []byte) (int, error) { c.n += len(p); return len(p), nil }

func TestConditionalConflictBothCodes(t *testing.T) {
	for _, c := range []struct {
		status int
		code   string
	}{{412, "PreconditionFailed"}, {409, "ConditionalRequestConflict"}} {
		a, srv, _ := newS3Test(t, S3Config{})
		srv.failCode, srv.failName = c.status, c.code
		_, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{IfNoneMatch: true})
		wantKind(t, err, ports.KindConflict)
		_, err = a.Put(ctx, objectstore.Files, "k", strings.NewReader("x"), objectstore.PutOpts{})
		if c.status == 409 {
			wantKind(t, err, ports.KindUnavailable) // an unconditional write has no create-only meaning for a 409
		}
	}
}

func TestEveryPutCarriesChecksum(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{})
	if _, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("hello"), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	h := srv.reqs[len(srv.reqs)-1]
	// SHA-256 of "hello", base64
	if got := h.Get("X-Amz-Checksum-Sha256"); got != "LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ=" {
		t.Errorf("checksum header %q", got)
	}
}

func TestLockedPutIsAlwaysCreateOnly(t *testing.T) {
	a, srv, clk := newS3Test(t, lockCfg())
	until := clk.Now().Add(time.Hour)
	if _, err := a.Put(ctx, objectstore.Audit, "k", strings.NewReader("x"), objectstore.PutOpts{RetainUntil: until}); err != nil {
		t.Fatal(err)
	}
	if srv.reqs[len(srv.reqs)-1].Get("If-None-Match") != "*" {
		t.Error("locked put without If-None-Match")
	}
	_, err := a.Put(ctx, objectstore.Audit, "k", strings.NewReader("y"), objectstore.PutOpts{RetainUntil: until})
	wantKind(t, err, ports.KindConflict)
}

// A writer creates the key between the adapter's checks and its PutObject: the locked write must lose atomically.
func TestLockedPutLosesToInterleavedWriter(t *testing.T) {
	a, srv, clk := newS3Test(t, lockCfg())
	srv.onPut = func(f *s3Server, k string) {
		if _, ok := f.objs[k]; !ok {
			f.objs[k] = &s3obj{data: []byte("other"), hdr: http.Header{}, until: clk.Now().Add(time.Hour).Format(time.RFC3339)}
		}
	}
	_, err := a.Put(ctx, objectstore.Audit, "k", strings.NewReader("mine"), objectstore.PutOpts{RetainUntil: clk.Now().Add(time.Hour)})
	wantKind(t, err, ports.KindConflict)
	if string(srv.objs["audit-real/k"].data) != "other" {
		t.Error("the interleaved object was replaced")
	}
}
