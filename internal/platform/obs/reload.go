package obs

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

const (
	// MaxReloadInterval is the hard cap: a level change is visible within 60 s (F00 2.2 platform/obs).
	MaxReloadInterval = 60 * time.Second
	// DefaultReloadInterval applies when the caller passes zero or a negative value.
	DefaultReloadInterval = 30 * time.Second
	sourceTimeout         = 2 * time.Second
)

// Source returns the raw level string (instance_config observability.level, flag override or env). It should honour ctx.
type Source func(ctx context.Context) (string, error)

// EnvSource reads OBS_LEVEL through getenv (nil means os.Getenv).
func EnvSource(getenv func(string) string) Source {
	if getenv == nil {
		getenv = os.Getenv
	}
	return func(context.Context) (string, error) { return getenv("OBS_LEVEL"), nil }
}

// Reloader re-reads a Source at most every interval (capped at 60 s) on the clock it was built with; no goroutine of its own.
// A failing, slow or invalid source keeps the last good level (start: DefaultLevel). Safe for concurrent use.
type Reloader struct {
	src          Source
	clk          clock.Clock
	every        time.Duration
	lvl          atomic.Int32
	nextNs       atomic.Int64
	inflight     atomic.Bool
	mu           sync.Mutex
	afterPublish func() // test seam, nil in production: runs in the refresh goroutine after the result is published
}

// NewReloader builds a Reloader; a nil clock is the system clock, a nil source never changes the level.
func NewReloader(src Source, clk clock.Clock, every time.Duration) *Reloader {
	if clk == nil {
		clk = clock.System()
	}
	if every <= 0 {
		every = DefaultReloadInterval
	}
	if every > MaxReloadInterval {
		every = MaxReloadInterval
	}
	r := &Reloader{src: src, clk: clk, every: every}
	r.lvl.Store(int32(DefaultLevel))
	return r
}

// Level returns the cached level, refreshing it first when the interval has elapsed (the first call always refreshes).
func (r *Reloader) Level(ctx context.Context) Level {
	if r.src != nil && r.clk.Now().UnixNano() >= r.nextNs.Load() {
		r.refresh(ctx)
	}
	return Level(r.lvl.Load())
}

// Current is Level with a background context; use it as Config.Level.
func (r *Reloader) Current() Level { return r.Level(context.Background()) }

func (r *Reloader) refresh(ctx context.Context) {
	if !r.mu.TryLock() {
		return
	}
	defer r.mu.Unlock()
	r.nextNs.Store(r.clk.Now().Add(r.every).UnixNano())
	if !r.inflight.CompareAndSwap(false, true) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sourceTimeout)
	defer cancel()
	type res struct {
		s   string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		var out res
		defer func() {
			if recover() != nil {
				out = res{err: context.Canceled}
			}
			// Release the slot before publishing the result, so a caller that sees
			// the result can never observe a still-busy slot and skip its next refresh.
			r.inflight.Store(false)
			ch <- out
			if r.afterPublish != nil {
				r.afterPublish()
			}
		}()
		s, err := r.src(ctx)
		out = res{s, err}
	}()
	select {
	case got := <-ch:
		if got.err != nil {
			return
		}
		if l, err := ParseLevel(got.s); err == nil {
			r.lvl.Store(int32(l)) //nolint:gosec // G115: value range is bounded by construction (masked, clamped or hashed)
		}
	case <-ctx.Done():
	}
}
