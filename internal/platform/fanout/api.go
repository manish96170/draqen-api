package fanout

import (
	"context"
	"errors"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Defaults and breaker constants quoted from F00 16.3 ("runs Parallel workers, applies the breaker (3 consecutive failures open for 30 s)")
// and multi-company-deployment.md section 8.2 ("default 8 placements at once"). The breaker is applied by U49, not by this package's stub.
const (
	DefaultParallel  = 8
	BreakerThreshold = 3
	BreakerOpenFor   = 30 * time.Second

	// DefaultPlacementTimeout applies when Options.PerPlacementTimeout <= 0. PROPOSAL awaiting owner confirmation (F00 16 rule 6 requires
	// a per-placement timeout but gives no duration). The parent context deadline still wins when it is shorter.
	DefaultPlacementTimeout = 30 * time.Second
)

// ErrNotImplemented is carried by every Result of the U72 stub; U49 replaces the body. It makes a premature caller fail closed
// instead of silently visiting no tenant.
var ErrNotImplemented = errors.New("fanout: ForEach runtime not implemented (F00-U49)")

// Options is frozen by F00 16.2. Parallel <= 0 means DefaultParallel. PerPlacementTimeout <= 0 means DefaultPlacementTimeout
// (never unbounded; proposal awaiting owner confirmation). The effective per-placement deadline is the shorter of the parent
// context deadline and the timeout. SkipIdleFor <= 0 disables the idle skip; the hint is
// tenant_summary.last_active_at, never used for correctness (a periodic full sweep passes 0).
type Options struct {
	Parallel            int
	PerPlacementTimeout time.Duration
	SkipIdleFor         time.Duration
}

// SkipReason says why fn was not run for a placement. SkipNone means "not skipped"; it does not prove fn ran, so callers read Err
// (the U72 stub leaves SkipNone with Err ErrNotImplemented). The set is closed; a new value needs a PR to the F00 owners.
// Consumers must treat an unknown value as a failure (see Result.Failed).
type SkipReason string

const (
	SkipNone        SkipReason = ""
	SkipIdle        SkipReason = "idle"         // no activity for SkipIdleFor (F00 16.3)
	SkipBreakerOpen SkipReason = "breaker_open" // BreakerThreshold consecutive failures, open for BreakerOpenFor (F00 16.3)
	SkipCanceled    SkipReason = "canceled"     // ctx ended before the placement started (proposal awaiting owner confirmation; not named in F00 16.2)
)

// Result is the outcome for one placement. F00 16.2 returns []Result but does not define it; the fields (placement, error,
// duration, skipped reason) are frozen by the U72 card. Exactly one Result per listed placement, in List order, never aborting the loop.
// A skipped placement has Skipped set and Duration 0; Err is nil for idle and breaker skips, and ctx.Err() for SkipCanceled.
// SkipCanceled is only for placements that never started; a started fn reports its own ctx error in Err.
// The Result/SkipReason shapes are a proposal awaiting owner confirmation.
type Result struct {
	Placement tenancy.Placement
	Err       error
	Duration  time.Duration
	Skipped   SkipReason
}

// Failed reports whether the placement did not complete cleanly: Err is set, or Skipped is not one of the known values.
func (r Result) Failed() bool {
	switch r.Skipped {
	case SkipNone, SkipIdle, SkipBreakerOpen, SkipCanceled:
		return r.Err != nil
	}
	return true
}

// PlacementContext derives the context for one fn call: the timeout is PerPlacementTimeout, or DefaultPlacementTimeout when it is
// <= 0. context.WithTimeout keeps the parent deadline when it is shorter, so the shorter of the two wins.
func PlacementContext(ctx context.Context, o Options) (context.Context, context.CancelFunc) {
	d := o.PerPlacementTimeout
	if d <= 0 {
		d = DefaultPlacementTimeout
	}
	return context.WithTimeout(ctx, d)
}

// ForEachFunc is the type of ForEach. Consumers (relay, scheduler, workers) accept this type so tests inject the testkit fake.
type ForEachFunc func(ctx context.Context, r tenancy.Resolver, f tenancy.ListFilter, o Options, fn func(ctx context.Context, p tenancy.Placement) error) []Result

var _ ForEachFunc = ForEach

// ForEach runs fn for every placement matching the filter with bounded parallelism, per-placement timeout and breaker.
// Errors are collected per placement, never abort the loop (F00 16.2). U72 stub: it lists through r.List and returns one Result per
// placement with ErrNotImplemented, without calling fn. If List fails it returns one Result with a zero Placement and that error.
// An empty List returns an empty slice with no error: ForEach is not an availability probe, so startup must not use it as one.
func ForEach(ctx context.Context, r tenancy.Resolver, f tenancy.ListFilter, _ Options, _ func(ctx context.Context, p tenancy.Placement) error) []Result {
	ps, err := r.List(ctx, f)
	if err != nil {
		return []Result{{Err: err}}
	}
	out := make([]Result, len(ps))
	for i, p := range ps {
		out[i] = Result{Placement: p, Err: ErrNotImplemented}
	}
	return out
}
