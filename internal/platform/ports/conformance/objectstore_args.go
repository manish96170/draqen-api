package conformance

import (
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func argOSCases() []Case[ObjectStoreSubject] {
	return []Case[ObjectStoreSubject]{
		osCase("invalid keys and buckets", func(x osx) {
			for _, k := range []string{"", "/a", "a/../b", "./a", "a\x00b", strings.Repeat("x", objectstore.MaxKeyBytes+1), "\xff"} {
				_, err := x.s.Put(bg(), x.b, k, strings.NewReader("x"), objectstore.PutOpts{})
				kindIs(x.t, err, ports.KindInvalid)
				_, err = x.s.Head(bg(), x.b, k)
				kindIs(x.t, err, ports.KindInvalid)
				_, _, err = x.s.Get(bg(), x.b, k, objectstore.GetOpts{})
				kindIs(x.t, err, ports.KindInvalid)
				kindIs(x.t, x.s.Delete(bg(), x.b, k), ports.KindInvalid)
			}
			_, err := x.s.Head(bg(), "nobucket", x.at("k"))
			kindIs(x.t, err, ports.KindInvalid)
		}),
		osLacks("version id is refused without the capability", func(x osx) {
			x.write(x.at("v"), "x", objectstore.PutOpts{})
			_, _, err := x.s.Get(bg(), x.b, x.at("v"), objectstore.GetOpts{VersionID: "v1"})
			kindIs(x.t, err, ports.KindUnsupported)
		}, objectstore.CapVersioning),
		osLacks("conditional put is refused without the capability", func(x osx) {
			_, err := x.s.Put(bg(), x.b, x.at("k"), strings.NewReader("x"), objectstore.PutOpts{IfNoneMatch: true})
			kindIs(x.t, err, ports.KindUnsupported)
		}, objectstore.CapConditionalPut),
		osLacks("range get is refused without the capability", func(x osx) {
			x.write(x.at("k"), "0123", objectstore.PutOpts{})
			_, _, err := x.s.Get(bg(), x.b, x.at("k"), objectstore.GetOpts{Range: &objectstore.Range{Start: 1, End: 2}})
			kindIs(x.t, err, ports.KindUnsupported)
		}, objectstore.CapRangeGet),
		osLacks("server side encryption is refused without the capability", func(x osx) {
			_, err := x.s.Put(bg(), x.b, x.at("k"), strings.NewReader("x"), objectstore.PutOpts{SSE: "conformance"})
			kindIs(x.t, err, ports.KindUnsupported)
		}, objectstore.CapServerSideEncryption),
		osLacks("retention is refused without the capability and stores nothing", func(x osx) {
			until := x.sub.Now().Add(time.Hour)
			_, err := x.s.Put(bg(), x.sub.LockBucket, x.at("k"), strings.NewReader("x"), objectstore.PutOpts{RetainUntil: until})
			kindIs(x.t, err, ports.KindUnsupported)
			_, err = x.s.Head(bg(), x.sub.LockBucket, x.at("k"))
			kindIs(x.t, err, ports.KindNotFound)
		}, objectstore.CapObjectLock),
	}
}
