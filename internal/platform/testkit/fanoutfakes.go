package testkit

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/fanout"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Compile-time assertion: FanOut.ForEach has the frozen fanout.ForEach signature (F00 16.2, U72).
var _ fanout.ForEachFunc = (*FanOut)(nil).ForEach

// FanOut is a deterministic fake of fanout.ForEach: it lists through the resolver and runs fn per placement with at most
// Options.Parallel (default fanout.DefaultParallel) concurrent calls. Results are in List order, one per placement, and errors never abort
// the loop. It applies fanout.PlacementContext (default timeout, parent deadline wins) but not the breaker (U49); it records the Options it was called with.
// Idle skip uses SetActive hints and Now; a placement with no hint is never skipped. Safe for concurrent use.
type FanOut struct {
	Now func() time.Time // default clock.System; also measures Duration

	mu       sync.Mutex
	active   map[uuid.UUID]time.Time
	opts     []fanout.Options
	inFlight int
	peak     int
}

// SetActive records the last-activity hint of a workspace.
func (f *FanOut) SetActive(ws uuid.UUID, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active == nil {
		f.active = map[uuid.UUID]time.Time{}
	}
	f.active[ws] = at
}

// Calls returns the Options of every ForEach call, in call order.
func (f *FanOut) Calls() []fanout.Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fanout.Options(nil), f.opts...)
}

// MaxInFlight is the highest number of concurrently running fn calls observed so far.
func (f *FanOut) MaxInFlight() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.peak
}

func (f *FanOut) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return clock.System().Now()
}

func (f *FanOut) idle(ws uuid.UUID, o fanout.Options) bool {
	if o.SkipIdleFor <= 0 {
		return false
	}
	f.mu.Lock()
	at, ok := f.active[ws]
	f.mu.Unlock()
	return ok && f.now().Sub(at) > o.SkipIdleFor
}

func (f *FanOut) enter() {
	f.mu.Lock()
	f.inFlight++
	f.peak = max(f.peak, f.inFlight)
	f.mu.Unlock()
}

func (f *FanOut) leave() {
	f.mu.Lock()
	f.inFlight--
	f.mu.Unlock()
}

func (f *FanOut) ForEach(ctx context.Context, r tenancy.Resolver, flt tenancy.ListFilter, o fanout.Options, fn func(ctx context.Context, p tenancy.Placement) error) []fanout.Result {
	f.mu.Lock()
	f.opts = append(f.opts, o)
	f.mu.Unlock()
	ps, err := r.List(ctx, flt)
	if err != nil {
		return []fanout.Result{{Err: err}}
	}
	out := make([]fanout.Result, len(ps))
	workers := o.Parallel
	if workers <= 0 {
		workers = fanout.DefaultParallel
	}
	idx := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < min(workers, len(ps)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idx {
				out[i] = f.one(ctx, ps[i], o, fn)
			}
		}()
	}
	for i := range ps {
		idx <- i
	}
	close(idx)
	wg.Wait()
	return out
}

func (f *FanOut) one(ctx context.Context, p tenancy.Placement, o fanout.Options, fn func(context.Context, tenancy.Placement) error) fanout.Result {
	if err := ctx.Err(); err != nil {
		return fanout.Result{Placement: clonePlacement(p), Err: err, Skipped: fanout.SkipCanceled}
	}
	if f.idle(p.WorkspaceID, o) {
		return fanout.Result{Placement: clonePlacement(p), Skipped: fanout.SkipIdle}
	}
	f.enter()
	defer f.leave()
	start := f.now()
	pctx, cancel := fanout.PlacementContext(ctx, o)
	defer cancel()
	err := fn(pctx, clonePlacement(p))
	return fanout.Result{Placement: clonePlacement(p), Err: err, Duration: f.now().Sub(start)}
}
