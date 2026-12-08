package awssdk

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

var ctx = context.Background()

func lockCfg() S3Config { return S3Config{LockBuckets: []objectstore.Bucket{objectstore.Audit}} }

func wantKind(t *testing.T, err error, k ports.Kind) {
	t.Helper()
	if ports.KindOf(err) != k {
		t.Fatalf("kind %q, want %q (%v)", ports.KindOf(err), k, err)
	}
}

func TestPutGetHeadRoundTrip(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{})
	info, err := a.Put(ctx, objectstore.Files, "a/b c+é.txt", strings.NewReader("hello"), objectstore.PutOpts{ContentType: "text/plain"})
	if err != nil || info.Size != 5 || info.ETag != "abc123" || info.VersionID != "v1" {
		t.Fatalf("%+v %v", info, err)
	}
	if o := srv.objs["files-real/a/b c+é.txt"]; o == nil || o.hdr.Get("Content-Type") != "text/plain" {
		t.Fatalf("stored %+v", o)
	}
	rc, gi, err := a.Get(ctx, objectstore.Files, "a/b c+é.txt", objectstore.GetOpts{})
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "hello" || gi.Size != 5 || gi.ContentType != "text/plain" || gi.Key != "a/b c+é.txt" {
		t.Fatalf("%q %+v", body, gi)
	}
	if hi, err := a.Head(ctx, objectstore.Files, "a/b c+é.txt"); err != nil || hi.Size != 5 {
		t.Fatalf("%+v %v", hi, err)
	}
}

func TestGetRangeAndNotFound(t *testing.T) {
	a, _, _ := newS3Test(t, S3Config{})
	_, _ = a.Put(ctx, objectstore.Files, "k", strings.NewReader("0123456789"), objectstore.PutOpts{})
	rc, _, err := a.Get(ctx, objectstore.Files, "k", objectstore.GetOpts{Range: &objectstore.Range{Start: 2, End: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(rc); string(b) != "234" {
		t.Errorf("range %q", b)
	}
	_ = rc.Close()
	_, _, err = a.Get(ctx, objectstore.Files, "missing", objectstore.GetOpts{})
	wantKind(t, err, ports.KindNotFound)
	_, err = a.Head(ctx, objectstore.Files, "missing")
	wantKind(t, err, ports.KindNotFound)
	_, _, err = a.Get(ctx, objectstore.Files, "k", objectstore.GetOpts{VersionID: "v"})
	wantKind(t, err, ports.KindUnsupported)
	if err := a.Delete(ctx, objectstore.Files, "missing"); err != nil {
		t.Errorf("delete of an absent key: %v", err)
	}
}

func TestConditionalPut(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{})
	if _, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("1"), objectstore.PutOpts{IfNoneMatch: true}); err != nil {
		t.Fatal(err)
	}
	if got := srv.reqs[len(srv.reqs)-1].Get("If-None-Match"); got != "*" {
		t.Errorf("If-None-Match %q", got)
	}
	_, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("2"), objectstore.PutOpts{IfNoneMatch: true})
	wantKind(t, err, ports.KindConflict)
	if !errors.Is(err, ports.ErrConflict) || strings.Contains(err.Error(), "secret-message") {
		t.Errorf("error %v", err)
	}
	if _, err := a.Put(ctx, objectstore.Files, "k", strings.NewReader("3"), objectstore.PutOpts{}); err != nil {
		t.Errorf("plain overwrite: %v", err)
	}
}

func TestKeyBucketValidation(t *testing.T) {
	a, srv, _ := newS3Test(t, S3Config{})
	long := strings.Repeat("a", objectstore.MaxKeyBytes+1)
	for _, k := range []string{"", "/abs", "a/../b", "a/./b", "..", long, "a\x00b", "a\nb"} {
		if _, err := a.Put(ctx, objectstore.Files, k, strings.NewReader("x"), objectstore.PutOpts{}); ports.KindOf(err) != ports.KindInvalid {
			t.Errorf("key %q: %v", k, err)
		}
	}
	_, err := a.Head(ctx, objectstore.Bucket("nope"), "k")
	wantKind(t, err, ports.KindInvalid)
	_, err = a.Head(ctx, objectstore.Mail, "k")
	wantKind(t, err, ports.KindInvalid)
	_, err = a.Put(ctx, objectstore.Files, "k", nil, objectstore.PutOpts{})
	wantKind(t, err, ports.KindInvalid)
	if len(srv.reqs) != 0 {
		t.Errorf("%d requests for invalid input", len(srv.reqs))
	}
}

func TestList(t *testing.T) {
	a, _, _ := newS3Test(t, S3Config{})
	for _, k := range []string{"p/1", "p/2", "p/3", "q/1"} {
		_, _ = a.Put(ctx, objectstore.Files, k, bytes.NewReader([]byte("ab")), objectstore.PutOpts{})
	}
	page, cur, err := a.List(ctx, objectstore.Files, "p/", "", 2)
	if err != nil || len(page) != 2 || cur != "p/2" || page[0].Key != "p/1" || page[0].Size != 2 {
		t.Fatalf("%+v %q %v", page, cur, err)
	}
	page, cur, err = a.List(ctx, objectstore.Files, "p/", cur, 2)
	if err != nil || len(page) != 1 || cur != "" || page[0].Key != "p/3" {
		t.Fatalf("%+v %q %v", page, cur, err)
	}
	for _, l := range []int{0, objectstore.MaxListLimit + 1} {
		_, _, err = a.List(ctx, objectstore.Files, "", "", l)
		wantKind(t, err, ports.KindInvalid)
	}
}
