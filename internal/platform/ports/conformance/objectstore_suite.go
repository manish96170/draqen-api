package conformance

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

// ObjectStoreSubject is what an objectstore factory returns. Bucket defaults to Files and LockBucket (where retention is enforced, for
// adapters whose lock needs a special bucket) to Bucket. Now is the clock the store judges retention by (default the system clock). Advance moves
// that clock; a store on a real clock leaves it nil, and the retention case then skips the "after the date" step.
type ObjectStoreSubject struct {
	Store      objectstore.Store
	Bucket     objectstore.Bucket
	LockBucket objectstore.Bucket
	Now        func() time.Time
	Advance    func(time.Duration)
}

// RunObjectStore runs the ObjectStore suite (portability.md 3.3) against the adapter the factory builds.
func RunObjectStore(t *testing.T, f Factory[ObjectStoreSubject]) {
	t.Helper()
	execute(tRunner{t}, f, func(s ObjectStoreSubject) ports.Caps { return s.Store.Caps() }, objectStoreCases())
}

type osx struct {
	t   T
	s   objectstore.Store
	b   objectstore.Bucket
	sub ObjectStoreSubject
	pre string
}

func newOSX(t T, s ObjectStoreSubject) osx {
	if s.Bucket == "" {
		s.Bucket = objectstore.Files
	}
	if s.LockBucket == "" {
		s.LockBucket = s.Bucket
	}
	if s.Now == nil {
		s.Now = clock.System().Now
	}
	return osx{t: t, s: s.Store, b: s.Bucket, sub: s, pre: "conf-" + uniq() + "/"}
}

func (x osx) at(n string) string { return x.pre + n }

func (x osx) write(key, body string, o objectstore.PutOpts) objectstore.Info {
	x.t.Helper()
	in, err := x.s.Put(bg(), x.b, key, strings.NewReader(body), o)
	noErr(x.t, err, "put "+key)
	return in
}

func (x osx) body(key string) string {
	x.t.Helper()
	rc, _, err := x.s.Get(bg(), x.b, key, objectstore.GetOpts{})
	noErr(x.t, err, "get "+key)
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	noErr(x.t, err, "read "+key)
	return string(b)
}

func osCase(name string, fn func(x osx), needs ...ports.Cap) Case[ObjectStoreSubject] {
	return Case[ObjectStoreSubject]{Name: name, Needs: needs, Run: func(t T, s ObjectStoreSubject) { fn(newOSX(t, s)) }}
}

func osLacks(name string, fn func(x osx), lacks ...ports.Cap) Case[ObjectStoreSubject] {
	c := osCase(name, fn)
	c.Lacks = lacks
	return c
}

func objectStoreCases() []Case[ObjectStoreSubject] {
	var all []Case[ObjectStoreSubject]
	for _, g := range [][]Case[ObjectStoreSubject]{basicOSCases(), moreBasicOSCases(), argOSCases(), capOSCases(), listOSCases(), presignOSCases()} {
		all = append(all, g...)
	}
	return all
}
