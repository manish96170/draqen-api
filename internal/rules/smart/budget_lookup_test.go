package smart

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// tickClock advances by d on every read, so time passes only through the evaluator's own checks.
type tickClock struct {
	cur time.Time
	d   time.Duration
}

func (c *tickClock) Now() time.Time { n := c.cur; c.cur = c.cur.Add(c.d); return n }

// A lookup that spends 50 ms and 1 ns of the budget is an error as soon as it returns.
func TestBudgetCheckedAfterLookup(t *testing.T) {
	env, fc, p := newEnv(t)
	p.onLookup = func() { fc.Advance(TimeBudget + time.Nanosecond) }
	if _, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText); codeOf(err) != CodeBudget {
		t.Fatalf("a lookup that overran the budget must fail: %v", err)
	}
}

func TestBudgetCheckedAfterLookupBoundary(t *testing.T) {
	env, fc, p := newEnv(t)
	p.onLookup = func() { fc.Advance(TimeBudget - time.Millisecond) }
	if _, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText); err != nil {
		t.Fatalf("49 ms inside the budget: %v", err)
	}
}

// With a clock that ticks 9 ms per read, only the check after the filter sees the overrun.
func TestBudgetCheckedAfterFilter(t *testing.T) {
	env, _, _ := newEnv(t)
	env.Budget = NewBudget(&tickClock{cur: t0, d: 9 * time.Millisecond})
	if _, err := mustParse(t, `{{issue.key|upper}}`).Eval(env, SinkText); codeOf(err) != CodeBudget {
		t.Fatalf("a filter that overran the budget must fail: %v", err)
	}
}

func spent(t *testing.T) (*Env, *clock.FakeClock, *mapProvider) {
	t.Helper()
	env, fc, p := newEnv(t)
	fc.Advance(TimeBudget - time.Millisecond) // 1 ms of real time is left for the lookup context
	return env, fc, p
}

func waitAbandoned(t *testing.T, want int64) {
	t.Helper()
	for i := 0; i < 400 && abandoned.Load() != want; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if got := abandoned.Load(); got != want {
		t.Fatalf("abandoned lookups = %d, want %d", got, want)
	}
}

type ctxProvider struct {
	fn func(ctx context.Context) (Value, bool, error)
}

func (p ctxProvider) Lookup(ctx context.Context, _ []Seg) (Value, bool, error) { return p.fn(ctx) }

func TestProviderHonouringContextEndsAtDeadline(t *testing.T) {
	env, _, _ := spent(t)
	env.Provider = ctxProvider{func(ctx context.Context) (Value, bool, error) {
		<-ctx.Done()
		return Value{}, false, ctx.Err()
	}}
	if _, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText); codeOf(err) != CodeBudget {
		t.Fatalf("a blocked lookup must end with the budget error: %v", err)
	}
	waitAbandoned(t, 0)
}

func TestProviderIgnoringContextIsAbandoned(t *testing.T) {
	env, _, _ := spent(t)
	release := make(chan struct{})
	env.Provider = ctxProvider{func(context.Context) (Value, bool, error) { <-release; return Str("late"), true, nil }}
	start := time.Now()
	_, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText)
	if codeOf(err) != CodeBudget || time.Since(start) > 5*time.Second {
		t.Fatalf("evaluation must end at the deadline: %v after %s", err, time.Since(start))
	}
	if abandoned.Load() != 1 {
		t.Fatalf("one lookup is still running, abandoned=%d", abandoned.Load())
	}
	close(release)
	waitAbandoned(t, 0)
}

func TestAbandonedLookupsAreBounded(t *testing.T) {
	release := make(chan struct{})
	block := ctxProvider{func(context.Context) (Value, bool, error) { <-release; return Value{}, false, nil }}
	for i := 0; i < MaxAbandonedLookups; i++ {
		env, _, _ := spent(t)
		env.Provider = block
		_, _ = mustParse(t, `{{issue.key}}`).Eval(env, SinkText)
	}
	waitAbandoned(t, MaxAbandonedLookups)
	env, _, p := newEnv(t)
	if _, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText); codeOf(err) != CodeBudget || p.calls != 0 {
		t.Fatalf("at the cap no new lookup may start: %v calls=%d", err, p.calls)
	}
	close(release)
	waitAbandoned(t, 0)
}

func TestProviderErrorAndPanicTextNeverReachTheError(t *testing.T) {
	const marker = "SECRET-MARKER-4711"
	for name, fn := range map[string]func(context.Context) (Value, bool, error){
		"error": func(context.Context) (Value, bool, error) { return Value{}, false, &Error{Code: "x", Detail: marker} },
		"panic": func(context.Context) (Value, bool, error) { panic(marker) },
	} {
		env, _, _ := newEnv(t)
		env.Provider = ctxProvider{fn}
		_, err := mustParse(t, `{{issue.key}}`).Eval(env, SinkText)
		if codeOf(err) != CodeProvider || strings.Contains(err.Error(), marker) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
