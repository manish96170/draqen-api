package translation_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

type meter struct{ plan, prov atomic.Int64 }

func (m *meter) Add(_ context.Context, _ uuid.UUID, _, dim string, n int64) {
	if dim == "" {
		m.plan.Add(n)
	} else {
		m.prov.Add(n)
	}
}

func i64(n int64) *int64 { return &n }

func newBudget(t *testing.T, plan *int64) (*translation.Budget, *store.MemLedger, *meter, *clock.FakeClock) {
	t.Helper()
	led, clk, m := store.NewMemLedger(), clock.Fake(t0), &meter{}
	b, err := translation.NewBudget(translation.BudgetDeps{Ledger: led, Clock: clk, Meter: m,
		Plan: func(context.Context, uuid.UUID) (int64, bool) {
			if plan == nil {
				return 0, false
			}
			return *plan, true
		}})
	if err != nil {
		t.Fatal(err)
	}
	return b, led, m, clk
}

func capOf(t *testing.T, err error) string {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeCostExceeded || ae.Status != 429 {
		t.Fatalf("want a 429 cost_exceeded error, got %v", err)
	}
	return ae.Extensions["cap"].(string)
}

func TestPlanCapRefusesWithCodedError(t *testing.T) {
	b, led, _, _ := newBudget(t, i64(100))
	p := translation.Provider{ID: "a", HardCap: true}
	res, err := b.Reserve(ctx, wsA, p, 60, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = res
	_, err = b.Reserve(ctx, wsA, translation.Provider{ID: "b", HardCap: true}, 41, nil)
	if capOf(t, err) != "plan" || !errors.Is(err, translation.ErrPlanCap) {
		t.Fatalf("got %v", err)
	}
	if led.Usage(wsA, t0, "b").Chars != 0 {
		t.Fatal("a refused reservation left chars behind")
	}
	if _, err := b.Reserve(ctx, wsA, translation.Provider{ID: "b"}, 40, nil); err != nil {
		t.Fatalf("exactly the limit must pass: %v", err)
	}
}

func TestProviderCapHardAndSoft(t *testing.T) {
	b, _, _, _ := newBudget(t, nil)
	hard := translation.Provider{ID: "h", MonthlyCap: i64(50), HardCap: true}
	if _, err := b.Reserve(ctx, wsA, hard, 51, nil); capOf(t, err) != "provider" {
		t.Fatalf("hard cap: %v", err)
	}
	soft := translation.Provider{ID: "s", MonthlyCap: i64(50)}
	if _, err := b.Reserve(ctx, wsA, soft, 500, nil); err != nil {
		t.Fatalf("soft cap must continue: %v", err)
	}
}

func TestOwnEndpointIsMeteredButExcludedFromPlanCap(t *testing.T) {
	b, led, _, _ := newBudget(t, i64(100))
	own := translation.Provider{ID: "own", OwnEndpoint: true, HardCap: true}
	if _, err := b.Reserve(ctx, wsA, own, 900, []string{"own"}); err != nil {
		t.Fatalf("own endpoint is not plan-capped: %v", err)
	}
	if _, err := b.Reserve(ctx, wsA, translation.Provider{ID: "ext", HardCap: true}, 100, []string{"own"}); err != nil {
		t.Fatalf("own endpoint chars must not count against the plan: %v", err)
	}
	if led.Usage(wsA, t0, "own").Chars != 900 {
		t.Fatal("own endpoint usage not metered")
	}
}

func TestCacheHitsServedWhenCapped(t *testing.T) {
	b, led, _, _ := newBudget(t, i64(10))
	p := translation.Provider{ID: "a", HardCap: true}
	if _, err := b.Reserve(ctx, wsA, p, 10, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Reserve(ctx, wsA, p, 1, nil); capOf(t, err) != "plan" {
		t.Fatalf("cap not reached: %v", err)
	}
	if res, err := b.Reserve(ctx, wsA, p, 0, nil); err != nil || res.Chars != 0 {
		t.Fatalf("a request with no miss is never refused: %v", err)
	}
	if err := b.RecordHits(ctx, wsA, "a", "r1", 5, 321); err != nil {
		t.Fatal(err)
	}
	if u := led.Usage(wsA, t0, "a"); u.CacheHits != 5 || u.CacheHitChars != 321 || u.Requests != 1 || u.Chars != 10 {
		t.Fatalf("%+v", u)
	}
}
