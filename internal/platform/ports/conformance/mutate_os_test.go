package conformance

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

type (
	os   = objectstore.Store
	bk   = objectstore.Bucket
	info = objectstore.Info
	popt = objectstore.PutOpts
)

// mutOS wraps a good store and replaces one behaviour; a nil hook passes through.
type mutOS struct {
	os
	put   func(n os, ctx context.Context, b bk, k string, r io.Reader, o popt) (info, error)
	get   func(n os, ctx context.Context, b bk, k string, o objectstore.GetOpts) (io.ReadCloser, info, error)
	head  func(n os, ctx context.Context, b bk, k string) (info, error)
	del   func(n os, ctx context.Context, b bk, k string) error
	list  func(n os, ctx context.Context, b bk, p, after string, l int) ([]info, string, error)
	up    func(n os, ctx context.Context, b bk, k string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error)
	caps  func(n os) ports.Caps
	probe func(n os) error
}

func (m *mutOS) Put(ctx context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
	if m.put != nil {
		return m.put(m.os, ctx, b, k, r, o)
	}
	return m.os.Put(ctx, b, k, r, o)
}

func (m *mutOS) Get(ctx context.Context, b bk, k string, o objectstore.GetOpts) (io.ReadCloser, info, error) {
	if m.get != nil {
		return m.get(m.os, ctx, b, k, o)
	}
	return m.os.Get(ctx, b, k, o)
}

func (m *mutOS) Head(ctx context.Context, b bk, k string) (info, error) {
	if m.head != nil {
		return m.head(m.os, ctx, b, k)
	}
	return m.os.Head(ctx, b, k)
}

func (m *mutOS) Delete(ctx context.Context, b bk, k string) error {
	if m.del != nil {
		return m.del(m.os, ctx, b, k)
	}
	return m.os.Delete(ctx, b, k)
}

func (m *mutOS) List(ctx context.Context, b bk, p, after string, l int) ([]info, string, error) {
	if m.list != nil {
		return m.list(m.os, ctx, b, p, after, l)
	}
	return m.os.List(ctx, b, p, after, l)
}

func (m *mutOS) PresignUpload(ctx context.Context, b bk, k string, ttl time.Duration, c objectstore.Constraints) (objectstore.Upload, error) {
	if m.up != nil {
		return m.up(m.os, ctx, b, k, ttl, c)
	}
	return m.os.PresignUpload(ctx, b, k, ttl, c)
}

func (m *mutOS) Caps() ports.Caps {
	if m.caps != nil {
		return m.caps(m.os)
	}
	return m.os.Caps()
}

func (m *mutOS) Probe(ctx context.Context) error {
	if m.probe != nil {
		return m.probe(m.os)
	}
	return m.os.Probe(ctx)
}

var allOSCaps = []ports.Cap{objectstore.CapConditionalPut, objectstore.CapObjectLock, objectstore.CapRangeGet, objectstore.CapPresignPut}

// checkOS runs the ObjectStore suite on a store broken by m and demands that the named cases fail.
func checkOS(t *testing.T, m *mutOS, flags []ports.Cap, want ...string) {
	t.Helper()
	rr := newRecRunner(t)
	execute[ObjectStoreSubject](rr, func(t T) ObjectStoreSubject {
		s := fakeStore(t, flags...)
		mm := *m
		mm.os = s.Store
		s.Store = &mm
		return s
	}, func(s ObjectStoreSubject) ports.Caps { return s.Store.Caps() }, objectStoreCases())
	rr.mustFail(want...)
}

func TestMutationObjectStoreWrites(t *testing.T) {
	cases := map[string]struct {
		m    *mutOS
		want []string
	}{
		"conditional put overwrites": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			o.IfNoneMatch = false
			return n.Put(c, b, k, r, o)
		}}, []string{"conditional put keeps the first object", "conditional put has one winner"}},
		"size is off by one": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			in, err := n.Put(c, b, k, r, o)
			in.Size++
			return in, err
		}}, []string{"round trip, overwrite and info"}},
		"body stops at a NUL": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			all, _ := io.ReadAll(r)
			before, _, _ := strings.Cut(string(all), "\x00")
			return n.Put(c, b, k, strings.NewReader(before), o)
		}}, []string{"binary and empty bodies"}},
		"double slash is merged": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			return n.Put(c, b, strings.ReplaceAll(k, "//", "/"), r, o)
		}}, []string{"a key and its children are different objects"}},
		"invalid key is stored under another name": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			if objectstore.ValidateKey(k) != nil {
				k = "fixed"
			}
			return n.Put(c, b, k, r, o)
		}}, []string{"invalid keys and buckets"}},
		"context ignored": {&mutOS{put: func(n os, _ context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			return n.Put(context.Background(), b, k, r, o)
		}}, []string{"cancelled context stores nothing"}},
		"retention silently dropped": {&mutOS{put: func(n os, c context.Context, b bk, k string, r io.Reader, o popt) (info, error) {
			o.RetainUntil = time.Time{}
			return n.Put(c, b, k, r, o)
		}}, []string{"object lock blocks overwrite and delete until the date"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { checkOS(t, tc.m, allOSCaps, tc.want...) })
	}
}
