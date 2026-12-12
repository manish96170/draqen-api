package adapters

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// TickEvent is the EventBridge Scheduler input of a tick (F00 8.11, F27 6.4). Two shapes:
//   - the schedule shape {"schedule":"tick-1m","ticks":["tick-outbox","tick-jobs"],"due":"..."}: every listed tick runs for the shared due slot;
//   - the legacy single shape {"tick":"tick-sla","due":"..."} (the partition creator in the migrate profile).
//
// Schedule is a label for logs and alarms only. A payload with both Tick and Ticks is ambiguous and rejected.
type TickEvent struct {
	Schedule string   `json:"schedule,omitempty"`
	Tick     string   `json:"tick,omitempty"`
	Ticks    []string `json:"ticks,omitempty"`
	Due      string   `json:"due"`
}

// MaxTicksPerEvent caps the list of one invocation (the largest schedule has 11).
const MaxTicksPerEvent = 32

// Per-tick budgets of F27 6.4: default 25 s, the two expiry ticks 10 s. minBudget is the least time left in the invocation that a tick may start with.
const (
	DefaultTickBudget = 25 * time.Second
	minBudget         = 2 * time.Second
)

var tickBudgets = map[string]time.Duration{"tick-expiry-security": 10 * time.Second, "tick-expiry-content": 10 * time.Second}

var (
	ErrBadTickEvent = errors.New("adapters: invalid tick event")
	// ErrTickFailed wraps the failures of the ticks of one invocation (joined), so the scheduler retries; handlers are idempotent per slot.
	ErrTickFailed = errors.New("adapters: tick failed")
)

// tickNameRE is the scheduler's tick-name rule. A dotted name (system.daily, usage.rollover) is a job kind run by a tick, never a tick,
// so it is a validation error here and is not skipped as unknown.
var tickNameRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

// ticker is scheduler.Scheduler (Handle and Has); the adapter does not import the scheduler.
type ticker interface {
	Handle(ctx context.Context, name string, due time.Time) error
	Has(name string) bool
}

// Tick result statuses.
const (
	TickOK      = "ok"
	TickSkipped = "skipped" // the name is not registered in this build (the feature is not built yet): never fails the invocation
	TickFailed  = "failed"
)

// TickStatus is the outcome of one tick; Error is a class text, never a payload.
type TickStatus struct {
	Tick   string `json:"tick"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	// DurationMS is the wall time of the tick (0 when it did not run).
	DurationMS int64 `json:"duration_ms,omitempty"`
}

// TickResult is the response body of the invocation.
type TickResult struct {
	Schedule string       `json:"schedule,omitempty"`
	Results  []TickStatus `json:"results"`
}

// budgetFor is the time one tick may use: its documented budget, cut to what is left of the invocation (less the safety margin). ok is false when
// there is not enough left to start.
func budgetFor(ctx context.Context, name string) (time.Duration, bool) {
	b, ok := tickBudgets[name]
	if !ok {
		b = DefaultTickBudget
	}
	if dl, has := ctx.Deadline(); has {
		left := dl.Sub(clock.From(ctx).Now())
		if left < minBudget {
			return 0, false
		}
		b = min(b, left-time.Second)
	}
	return b, true
}

// logResults writes one structured line per tick. When the invocation fails, the Lambda runtime returns only an error payload and drops the
// result body, so these log lines (safe fields only: component = schedule, kind = tick, status, duration_ms, code = error class) are where per-tick outcomes live.
func logResults(ctx context.Context, res TickResult) {
	l := obs.Logger(ctx)
	for _, r := range res.Results {
		lvl := slog.LevelInfo
		if r.Status == TickFailed {
			lvl = slog.LevelError
		}
		l.LogAttrs(ctx, lvl, "tick result", slog.String("component", res.Schedule), slog.String("kind", r.Tick), slog.String("status", r.Status),
			slog.Int64("duration_ms", r.DurationMS), slog.String("code", r.Error))
	}
}

// TickHandler is the Lambda entry of the scheduler function. A legacy {tick,due} event runs that one tick and returns its error unchanged.
// A schedule event runs every listed tick concurrently under its own budget (F27 6.4: a failed tick never blocks the others) and the result lists
// each one. A registered tick that fails, or has no budget left to start, makes the invocation fail with the joined errors, so EventBridge
// Scheduler retries the whole slot (ticks are idempotent per due slot). A name that is not registered is reported as skipped and does not fail it.
func TickHandler(t ticker) func(context.Context, TickEvent) (TickResult, error) {
	return func(ctx context.Context, e TickEvent) (TickResult, error) {
		names, due, err := ParseTicks(e)
		if err != nil {
			return TickResult{}, err
		}
		if len(e.Ticks) == 0 {
			err := t.Handle(ctx, names[0], due)
			st := TickStatus{Tick: names[0], Status: TickOK}
			if err != nil {
				st.Status, st.Error = TickFailed, "see the invocation error"
			}
			return TickResult{Results: []TickStatus{st}}, err
		}
		res := TickResult{Schedule: e.Schedule, Results: make([]TickStatus, len(names))}
		errs := make([]error, len(names))
		var wg sync.WaitGroup
		for i, n := range names {
			res.Results[i] = TickStatus{Tick: n, Status: TickOK}
			if !t.Has(n) {
				res.Results[i].Status = TickSkipped
				continue
			}
			b, ok := budgetFor(ctx, n)
			if !ok {
				res.Results[i].Status, res.Results[i].Error, errs[i] = TickFailed, "no time left to start", errors.New("no time left to start")
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				tctx, cancel := context.WithTimeout(ctx, b)
				defer cancel()
				start := clock.From(ctx).Now()
				if err := t.Handle(tctx, n, due); err != nil {
					res.Results[i].Status, res.Results[i].Error, errs[i] = TickFailed, "failed", err
				}
				res.Results[i].DurationMS = clock.From(ctx).Now().Sub(start).Milliseconds()
			}()
		}
		wg.Wait()
		logResults(ctx, res)
		var all []error
		for i, err := range errs {
			if err != nil {
				all = append(all, fmt.Errorf("%w: %s: %w", ErrTickFailed, names[i], err))
			}
		}
		return res, errors.Join(all...)
	}
}
