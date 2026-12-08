// Package fake holds deterministic Translators for tests of the provider layer and of its callers.
package fake

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/translation/providers"
)

// Fake translates "text" to "[target] text". Behaviour knobs are plain fields; set them before first use.
type Fake struct {
	K         providers.Kind
	Local     bool
	MaxSegs   int
	Latency   time.Duration // each call waits this long, or until its context ends
	FailFirst int           // the first N calls fail with Err
	Err       error         // error of failing calls; default ErrTransient
	Always    bool          // every call fails with Err
	SegErrs   map[int]error // per-segment errors by index (partial failure)
	Billed    int           // BilledChars returned; default: runes of the segments

	mu    sync.Mutex
	calls int
	seen  [][]string
}

// New returns a working fake of the given kind.
func New(k providers.Kind, local bool) *Fake { return &Fake{K: k, Local: local} }

// Failing returns a fake whose every call fails with err.
func Failing(k providers.Kind, err error) *Fake { return &Fake{K: k, Err: err, Always: true} }

// Slow returns a fake that takes d per call (honouring cancellation).
func Slow(k providers.Kind, d time.Duration) *Fake { return &Fake{K: k, Latency: d} }

// Flaky returns a fake that fails its first n calls with ErrTransient, then works.
func Flaky(k providers.Kind, n int) *Fake { return &Fake{K: k, FailFirst: n} }

func (f *Fake) Kind() providers.Kind { return f.K }

func (f *Fake) Caps() providers.Caps {
	m := f.MaxSegs
	if m == 0 {
		m = 100
	}
	return providers.Caps{Markup: providers.MarkupPlain, MaxCharsPerReq: 5000, MaxSegsPerReq: m, LocalOnly: f.Local}
}

// Calls returns the number of Translate calls made.
func (f *Fake) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// Seen returns a copy of the segment lists the fake received (test inspection of what left the process).
func (f *Fake) Seen() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.seen...)
}

func (f *Fake) Translate(ctx context.Context, r providers.Request) (providers.Response, error) {
	f.mu.Lock()
	f.calls++
	n := f.calls
	f.seen = append(f.seen, append([]string(nil), r.Segments...))
	f.mu.Unlock()
	if f.Latency > 0 {
		t := time.NewTimer(f.Latency)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return providers.Response{}, ctx.Err()
		}
	}
	if f.Always || n <= f.FailFirst {
		if f.Err != nil {
			return providers.Response{}, f.Err
		}
		return providers.Response{}, providers.ErrTransient
	}
	return f.respond(r), nil
}

func (f *Fake) respond(r providers.Request) providers.Response {
	out := providers.Response{Segments: make([]string, len(r.Segments))}
	chars := 0
	for i, s := range r.Segments {
		out.Segments[i] = "[" + r.Target + "] " + s
		chars += len([]rune(s))
		if e := f.SegErrs[i]; e != nil {
			if out.Errs == nil {
				out.Errs = make([]error, len(r.Segments))
			}
			out.Errs[i] = e
		}
	}
	out.BilledChars = chars
	if f.Billed > 0 {
		out.BilledChars = f.Billed
	}
	return out
}

func (f *Fake) Detect(context.Context, []string) ([]providers.Detection, error) {
	return nil, providers.ErrUnsupported
}

func (f *Fake) SyncGlossary(context.Context, providers.NativeGlossary) (string, error) {
	return "", providers.ErrUnsupported
}

func (f *Fake) Test(ctx context.Context) error {
	r, err := f.Translate(ctx, providers.Request{Segments: []string{"Hello"}, Target: "es"})
	if err != nil {
		return err
	}
	if strings.TrimSpace(r.Segments[0]) == "" {
		return providers.ErrTransient
	}
	return nil
}
