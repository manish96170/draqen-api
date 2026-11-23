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
)

// ErrNotImplemented is carried by every Result of the U72 stub; U49 replaces the body. It makes a premature caller fail closed
// instead of silently visiting no tenant.
var ErrNotImplemented = errors.New("fanout: ForEach runtime not implemented (F00-U49)")

// Options is frozen by F00 16.2. Parallel <= 0 means DefaultParallel. PerPlacementTimeout <= 0 means no timeout at this layer
// (the spec gives no default: owner question, U49 may set one per caller). SkipIdleFor <= 0 disables the idle skip; the hint is
// tenant_summary.last_active_at, never used for correctness (a periodic full sweep passes 0).
type Options struct {
	Parallel            int
	PerPlacementTimeout time.Duration
	SkipIdleFor         time.Duration
}

// SkipReason says why fn was not run for a placement. Empty means fn ran. The set is closed; a new value needs a PR to the F00 owners.
type SkipReason string

const (
	SkipNone        SkipReason = ""
	SkipIdle        SkipReason = "idle"         // no activity for SkipIdleFor (F00 16.3)
	SkipBreakerOpen SkipReason = "breaker_open" // BreakerThreshold consecutive failures, open for BreakerOpenFor (F00 16.3)
	SkipCanceled    SkipReason = "canceled"     // ctx ended before the placement started (owner question: not named in F00 16.2)
)

// Result is the outcome for one placement. F00 16.2 returns []Result but does not define it; the fields (placement, error,
// duration, skipped reason) are frozen by the U72 card. Exactly one Result per listed placement, in List order, never aborting the loop.
// A skipped placement has Skipped set and Duration 0; Err is nil for idle and breaker skips, and ctx.Err() for SkipCanceled.
type Result struct {
	Placement tenancy.Placement
	Err       error
	Duration  time.Duration
	Skipped   SkipReason
}

// ForEachFunc is the type of ForEach. Consumers (relay, scheduler, workers) accept this type so tests inject the testkit fake.
type ForEachFunc func(ctx context.Context, r tenancy.Resolver, f tenancy.ListFilter, o Options, fn func(ctx context.Context, p tenancy.Placement) error) []Result

var _ ForEachFunc = ForEach

// ForEach runs fn for every placement matching the filter with bounded parallelism, per-placement timeout and breaker.
// Errors are collected per placement, never abort the loop (F00 16.2). U72 stub: it lists through r.List and returns one Result per
// placement with ErrNotImplemented, without calling fn. If List fails it returns one Result with a zero Placement and that error.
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
