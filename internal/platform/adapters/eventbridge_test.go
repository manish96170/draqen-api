package adapters

import (
	"bytes"
	"strings"

	"context"
	"encoding/json"
	"errors"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"sync"
	"testing"
	"time"
)

type fake struct {
	mu      sync.Mutex
	known   map[string]error
	ran     []string
	due     map[string]time.Time
	budgets map[string]time.Duration
}

func newFake(known ...string) *fake {
	f := &fake{known: map[string]error{}, due: map[string]time.Time{}, budgets: map[string]time.Duration{}}
	for _, k := range known {
		f.known[k] = nil
	}
	return f
}

func (f *fake) Has(n string) bool { _, ok := f.known[n]; return ok }

func (f *fake) Handle(ctx context.Context, n string, due time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran = append(f.ran, n)
	f.due[n] = due
	if dl, ok := ctx.Deadline(); ok {
		f.budgets[n] = time.Until(dl)
	}
	return f.known[n]
}

const due = "2026-12-05T12:00:00+02:00"

var utcDue = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func event(t *testing.T, raw string) TickEvent {
	t.Helper()
	var e TickEvent
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestLegacySingleTick(t *testing.T) {
	f := newFake("tick-sla")
	res, err := TickHandler(f)(context.Background(), event(t, `{"tick":"tick-sla","due":"`+due+`"}`))
	if err != nil || len(f.ran) != 1 || !f.due["tick-sla"].Equal(utcDue) || f.due["tick-sla"].Location() != time.UTC {
		t.Fatalf("%v %v %v", err, f.ran, f.due)
	}
	if len(res.Results) != 1 || res.Results[0].Status != TickOK {
		t.Fatalf("%+v", res)
	}
}

func TestLegacyReturnsTheTickError(t *testing.T) {
	f := newFake("a")
	f.known["a"] = errors.New("boom")
	res, err := TickHandler(f)(context.Background(), event(t, `{"tick":"a","due":"`+due+`"}`))
	if err == nil || err.Error() != "boom" || res.Results[0].Status != TickFailed {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestScheduleFansOutEveryTickWithTheSharedDue(t *testing.T) {
	f := newFake("tick-outbox", "tick-jobs", "tick-expiry-security")
	raw := `{"schedule":"tick-1m","ticks":["tick-outbox","tick-jobs","tick-expiry-security","tick-sla"],"due":"` + due + `"}`
	res, err := TickHandler(f)(context.Background(), event(t, raw))
	if err != nil || len(f.ran) != 3 || res.Schedule != "tick-1m" {
		t.Fatalf("%v %v %+v", err, f.ran, res)
	}
	want := []string{TickOK, TickOK, TickOK, TickSkipped}
	for i, r := range res.Results {
		if r.Status != want[i] {
			t.Fatalf("%d %+v", i, r)
		}
	}
	for _, n := range f.ran {
		if !f.due[n].Equal(utcDue) {
			t.Fatalf("%s got due %v", n, f.due[n])
		}
	}
}

func TestFailingTickFailsTheInvocationAndOthersStillRun(t *testing.T) {
	f := newFake("a", "b", "c")
	f.known["b"] = errors.New("boom")
	res, err := TickHandler(f)(context.Background(), event(t, `{"ticks":["a","b","c"],"due":"`+due+`"}`))
	if !errors.Is(err, ErrTickFailed) || len(f.ran) != 3 {
		t.Fatalf("%v %v", err, f.ran)
	}
	if res.Results[0].Status != TickOK || res.Results[1].Status != TickFailed || res.Results[2].Status != TickOK {
		t.Fatalf("%+v", res)
	}
}

func TestPerTickBudgets(t *testing.T) {
	f := newFake("tick-expiry-content", "tick-sla")
	if _, err := TickHandler(f)(context.Background(), event(t, `{"ticks":["tick-expiry-content","tick-sla"],"due":"`+due+`"}`)); err != nil {
		t.Fatal(err)
	}
	if b := f.budgets["tick-expiry-content"]; b > 10*time.Second || b < 9*time.Second {
		t.Fatalf("expiry budget %v", b)
	}
	if b := f.budgets["tick-sla"]; b > DefaultTickBudget || b < 24*time.Second {
		t.Fatalf("default budget %v", b)
	}
}

func TestBudgetIsCutToTheInvocationAndNothingStartsWithoutOne(t *testing.T) {
	f := newFake("a")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := TickHandler(f)(ctx, event(t, `{"ticks":["a"],"due":"`+due+`"}`)); err != nil || f.budgets["a"] > 5*time.Second {
		t.Fatalf("%v %v", err, f.budgets)
	}
	g := newFake("a")
	ctx2, cancel2 := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel2()
	res, err := TickHandler(g)(ctx2, event(t, `{"ticks":["a"],"due":"`+due+`"}`))
	if !errors.Is(err, ErrTickFailed) || len(g.ran) != 0 || res.Results[0].Status != TickFailed {
		t.Fatalf("%v %v %+v", err, g.ran, res)
	}
}

func TestResultsAreLoggedWithSafeFieldsOnFailure(t *testing.T) {
	var out bytes.Buffer
	obs.Configure(obs.Config{Out: &out})
	f := newFake("a", "b")
	f.known["b"] = errors.New("secret detail")
	_, err := TickHandler(f)(context.Background(), event(t, `{"schedule":"tick-1m","ticks":["a","b","c"],"due":"`+due+`"}`))
	if err == nil {
		t.Fatal("no error")
	}
	log := out.String()
	for _, w := range []string{`"kind":"a"`, `"kind":"b"`, `"status":"failed"`, `"status":"skipped"`, `"component":"tick-1m"`, `duration_ms`, `"code"`} {
		if !strings.Contains(log, w) {
			t.Errorf("log lacks %s: %s", w, log)
		}
	}
	if strings.Contains(log, "secret detail") {
		t.Fatal("the error text was logged")
	}
}
