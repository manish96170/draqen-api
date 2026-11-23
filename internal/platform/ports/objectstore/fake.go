package objectstore

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
)

const maxFakeObject = 16 << 20

var fullList = []ports.Cap{CapPresignPost, CapPresignPut, CapConditionalPut, CapObjectLock, CapRangeGet, CapServerSideEncryption, CapLifecycleExpiry}

// Fake is a deterministic, goroutine-safe in-memory Store. It implements presign_post, presign_put, conditional_put, object_lock,
// range_get, server_side_encryption and lifecycle_expiry (declarative only); NewFake rejects any other capability rather than lie about it.
// Object lock semantics: an object with RetainUntil in the future can be neither deleted nor overwritten (no versioning here).
// Time comes from the injected clock. The URLs it returns are fake.invalid and carry no credential. fmt never prints object content.
type Fake struct {
	mu       sync.Mutex
	caps     ports.Caps
	clk      clock.Clock
	objs     map[Bucket]map[string]*object
	probeErr error
}

type object struct {
	info Info
	data []byte
}

var _ Store = (*Fake)(nil)

// FullCaps is every flag the Fake can honour.
func FullCaps() ports.Caps {
	return ports.NewCaps(fullList, nil)
}

// NewFake returns a Fake reporting a copy of caps. A flag or limit outside what the Fake implements is KindInvalid.
func NewFake(clk clock.Clock, caps ports.Caps) (*Fake, error) {
	if clk == nil {
		return nil, bad("NewFake", "nil clock")
	}
	if err := caps.Validate(fullList, nil); err != nil {
		return nil, err
	}
	f := &Fake{caps: caps.Clone(), clk: clk, objs: map[Bucket]map[string]*object{}}
	for _, b := range Buckets() {
		f.objs[b] = map[string]*object{}
	}
	return f, nil
}

func (*Fake) Provider() string { return "fake" }

func (f *Fake) Caps() ports.Caps { return f.caps.Clone() }

func (f *Fake) Probe(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ports.Sanitize("objectstore", "Probe", f.probeErr)
}

// SetProbeError makes Probe return err (nil clears it).
func (f *Fake) SetProbeError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeErr = err
}

// String and GoString keep object content out of logs.
func (*Fake) String() string   { return "objectstore.Fake(redacted)" }
func (*Fake) GoString() string { return "objectstore.Fake(redacted)" }

func ctxErr(ctx context.Context, op string) error {
	if err := ctx.Err(); err != nil {
		return &ports.Error{Kind: ports.KindTimeout, Port: "objectstore", Op: op, Cause: err}
	}
	return nil
}
