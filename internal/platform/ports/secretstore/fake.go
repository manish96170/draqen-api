package secretstore

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Fake is a deterministic, goroutine-safe in-memory Store serving the schemes given to NewFake. Values are copied in and out.
type Fake struct {
	mu       sync.Mutex
	schemes  map[string]bool
	vals     map[string][]byte
	probeErr error
}

var _ Store = (*Fake)(nil)

// NewFake serves the listed schemes (all of Schemes when none is given).
func NewFake(schemes ...string) (*Fake, error) {
	if len(schemes) == 0 {
		schemes = Schemes()
	}
	f := &Fake{schemes: map[string]bool{}, vals: map[string][]byte{}}
	for _, s := range schemes {
		if _, err := ParseRef(s + "://x"); err != nil {
			return nil, err
		}
		f.schemes[s] = true
	}
	return f, nil
}

func (*Fake) Provider() string { return "fake" }

func (*Fake) Caps() ports.Caps { return ports.NewCaps(nil, nil) }

func (f *Fake) Probe(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ports.Sanitize("secretstore", "Probe", f.probeErr)
}

// SetProbeError makes Probe return err (nil clears it).
func (f *Fake) SetProbeError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeErr = err
}

// Set stores a copy of value under ref (test setup).
func (f *Fake) Set(ref string, value []byte) error {
	r, err := ParseRef(ref)
	if err != nil {
		return err
	}
	if !f.schemes[r.Scheme] {
		return ports.Unsupported("secretstore", "Set", "scheme not served")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.vals[ref] = append([]byte(nil), value...)
	return nil
}

func (f *Fake) Get(ctx context.Context, ref string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, &ports.Error{Kind: ports.KindTimeout, Port: "secretstore", Op: "Get", Cause: err}
	}
	r, err := ParseRef(ref)
	if err != nil {
		return nil, err
	}
	if !f.schemes[r.Scheme] {
		return nil, ports.Unsupported("secretstore", "Get", "scheme "+r.Scheme+" not served")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.vals[ref]
	if !ok {
		return nil, ports.NotFound("secretstore", "Get", "scheme "+r.Scheme)
	}
	return append([]byte(nil), v...), nil
}

// String and GoString keep values out of logs.
func (*Fake) String() string   { return "secretstore.Fake(redacted)" }
func (*Fake) GoString() string { return "secretstore.Fake(redacted)" }
