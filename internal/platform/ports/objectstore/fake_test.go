package objectstore

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
)

var t0 = time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)

func newFake(t *testing.T, caps ports.Caps) (*Fake, *clock.FakeClock) {
	t.Helper()
	c := clock.Fake(t0)
	f, err := NewFake(c, caps)
	if err != nil {
		t.Fatal(err)
	}
	return f, c
}

func put(t *testing.T, f *Fake, b Bucket, key, body string, o PutOpts) Info {
	t.Helper()
	i, err := f.Put(context.Background(), b, key, strings.NewReader(body), o)
	if err != nil {
		t.Fatalf("put %q: %v", key, err)
	}
	return i
}

func TestPutGetHeadDeleteRoundTrip(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	ctx := context.Background()
	i := put(t, f, Files, "a/b c+é.txt", "hello", PutOpts{ContentType: "text/plain"})
	if i.Size != 5 || i.Bucket != Files || !i.ModTime.Equal(t0) || i.ETag == "" {
		t.Fatalf("info %+v", i)
	}
	rc, gi, err := f.Get(ctx, Files, "a/b c+é.txt", GetOpts{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rc)
	if string(b) != "hello" || gi != i {
		t.Fatalf("get %q %+v", b, gi)
	}
	if h, err := f.Head(ctx, Files, "a/b c+é.txt"); err != nil || h != i {
		t.Fatalf("head %+v %v", h, err)
	}
	if err := f.Delete(ctx, Files, "a/b c+é.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Head(ctx, Files, "a/b c+é.txt"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("head after delete: %v", err)
	}
	if err := f.Delete(ctx, Files, "a/b c+é.txt"); err != nil {
		t.Fatalf("delete of absent key must be nil: %v", err)
	}
	if _, _, err := f.Get(ctx, Files, "nope", GetOpts{}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("get absent: %v", err)
	}
}

func TestBucketsAreIsolatedAndClosed(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	put(t, f, Files, "k", "x", PutOpts{})
	if _, err := f.Head(context.Background(), Exports, "k"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-bucket read: %v", err)
	}
	_, err := f.Put(context.Background(), "other", "k", strings.NewReader("x"), PutOpts{})
	if !errors.Is(err, ports.ErrInvalid) {
		t.Fatalf("unknown bucket: %v", err)
	}
	if got := Buckets(); len(got) != 5 || got[0] != "files" || got[4] != "site" {
		t.Fatalf("buckets %v", got)
	}
}

func TestKeyRules(t *testing.T) {
	ok := []string{"a", "a/b", "ünï/☃", "with space", "plus+sign", strings.Repeat("a", MaxKeyBytes)}
	bad := []string{"", "/lead", "a/../b", "./a", "a/.", "..", "a\x00b", "a\nb", "\xff", strings.Repeat("a", MaxKeyBytes+1)}
	for _, k := range ok {
		if err := ValidateKey(k); err != nil {
			t.Errorf("%q: %v", k, err)
		}
	}
	for _, k := range bad {
		if err := ValidateKey(k); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%q accepted", k)
		}
	}
}

func TestMutatingReturnedBytesDoesNotChangeStore(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	put(t, f, Files, "k", "abc", PutOpts{})
	rc, _, _ := f.Get(context.Background(), Files, "k", GetOpts{})
	b, _ := io.ReadAll(rc)
	b[0] = 'X'
	rc, _, _ = f.Get(context.Background(), Files, "k", GetOpts{})
	if b2, _ := io.ReadAll(rc); string(b2) != "abc" {
		t.Fatalf("aliased: %q", b2)
	}
}

func TestListPaginationOrderPrefixAndLimits(t *testing.T) {
	f, _ := newFake(t, FullCaps())
	for _, k := range []string{"p/3", "p/1", "q/1", "p/2", "p/4"} {
		put(t, f, Files, k, "x", PutOpts{})
	}
	var got []string
	after := ""
	for pages := 0; pages < 5; pages++ {
		infos, next, err := f.List(context.Background(), Files, "p/", after, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range infos {
			got = append(got, i.Key)
		}
		if next == "" {
			break
		}
		after = next
	}
	if strings.Join(got, ",") != "p/1,p/2,p/3,p/4" {
		t.Fatalf("got %v", got)
	}
	for _, lim := range []int{0, -1, MaxListLimit + 1} {
		if _, _, err := f.List(context.Background(), Files, "", "", lim); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("limit %d accepted", lim)
		}
	}
}
