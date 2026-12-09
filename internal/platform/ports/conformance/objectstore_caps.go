package conformance

import (
	"io"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func capOSCases() []Case[ObjectStoreSubject] {
	return []Case[ObjectStoreSubject]{
		osCase("range get", func(x osx) {
			x.write(x.at("k"), "0123456789", objectstore.PutOpts{})
			for _, tc := range []struct {
				r    objectstore.Range
				want string
			}{{objectstore.Range{Start: 2, End: 4}, "234"}, {objectstore.Range{Start: 7, End: -1}, "789"}, {objectstore.Range{Start: 8, End: 99}, "89"}} {
				rc, _, err := x.s.Get(bg(), x.b, x.at("k"), objectstore.GetOpts{Range: &tc.r})
				noErr(x.t, err, "range get")
				if b, _ := io.ReadAll(rc); string(b) != tc.want {
					x.t.Errorf("range %+v gave %q, want %q", tc.r, b, tc.want)
				}
				_ = rc.Close()
			}
		}, objectstore.CapRangeGet),
		osCase("invalid ranges", func(x osx) {
			x.write(x.at("k"), "0123456789", objectstore.PutOpts{})
			for _, r := range []objectstore.Range{{Start: -1, End: 2}, {Start: 5, End: 2}, {Start: 20, End: -1}} {
				_, _, err := x.s.Get(bg(), x.b, x.at("k"), objectstore.GetOpts{Range: &r})
				kindIs(x.t, err, ports.KindInvalid)
			}
		}, objectstore.CapRangeGet),
		osCase("object lock blocks overwrite and delete until the date", lockCase, objectstore.CapObjectLock),
	}
}

func lockCase(x osx) {
	lb, key := x.sub.LockBucket, x.at("locked")
	until := x.sub.Now().Add(time.Hour)
	_, err := x.s.Put(bg(), lb, key, strings.NewReader("a"), objectstore.PutOpts{RetainUntil: until})
	noErr(x.t, err, "locked put")
	h, err := x.s.Head(bg(), lb, key)
	if err != nil || h.RetainUntil.Sub(until).Abs() > 2*time.Second {
		x.t.Fatalf("head %+v %v", h, err)
	}
	_, err = x.s.Put(bg(), lb, key, strings.NewReader("b"), objectstore.PutOpts{})
	kindIs(x.t, err, ports.KindConflict)
	kindIs(x.t, x.s.Delete(bg(), lb, key), ports.KindConflict)
	_, err = x.s.Put(bg(), lb, x.at("past"), strings.NewReader("b"), objectstore.PutOpts{RetainUntil: x.sub.Now().Add(-time.Minute)})
	kindIs(x.t, err, ports.KindInvalid)
	rc, _, err := x.s.Get(bg(), lb, key, objectstore.GetOpts{})
	noErr(x.t, err, "get locked")
	if b, _ := io.ReadAll(rc); string(b) != "a" {
		x.t.Errorf("locked object changed to %q", b)
	}
	_ = rc.Close()
	if x.sub.Advance == nil {
		return
	}
	x.sub.Advance(2 * time.Hour)
	noErr(x.t, x.s.Delete(bg(), lb, key), "delete after the retention date")
}
