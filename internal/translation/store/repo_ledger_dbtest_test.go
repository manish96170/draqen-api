//go:build dbtest

package store_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

func i64(n int64) *int64 { return &n }

func newLedger(t *testing.T) (*store.PgLedger, db.DB) {
	t.Helper()
	h := openDB(t)
	l, err := store.NewPgLedger(h)
	if err != nil {
		t.Fatal(err)
	}
	return l, h
}

func req(ws uuid.UUID, provider string, n int64) translation.ReserveRequest {
	return translation.ReserveRequest{WS: ws, Month: month, Provider: provider, Chars: n}
}

func used(t *testing.T, h db.DB, ws uuid.UUID, provider string) int64 {
	t.Helper()
	return scalar(t, h, ws, "SELECT coalesce(sum(chars_translated), 0)::bigint FROM translation_usage WHERE provider = $1", provider)
}

func TestLedgerPlanAndProviderCaps(t *testing.T) {
	l, h := newLedger(t)
	r := req(wsA, "a", 60)
	r.PlanCap = i64(100)
	if _, err := l.Reserve(bg, r); err != nil {
		t.Fatal(err)
	}
	r2 := req(wsA, "b", 41)
	r2.PlanCap = i64(100)
	if _, err := l.Reserve(bg, r2); !errors.Is(err, translation.ErrPlanCap) {
		t.Fatalf("plan cap: %v", err)
	}
	if used(t, h, wsA, "b") != 0 {
		t.Fatal("refused reservation left a row")
	}
	r3 := req(wsA, "b", 41)
	r3.ProviderCap = i64(40)
	if _, err := l.Reserve(bg, r3); !errors.Is(err, translation.ErrProviderCap) {
		t.Fatalf("provider cap on a new row: %v", err)
	}
	r4 := req(wsA, "a", 10)
	r4.ProviderCap = i64(65)
	if _, err := l.Reserve(bg, r4); !errors.Is(err, translation.ErrProviderCap) {
		t.Fatalf("provider cap on an existing row: %v", err)
	}
	r4.ProviderCap = i64(70)
	if _, err := l.Reserve(bg, r4); err != nil || used(t, h, wsA, "a") != 70 {
		t.Fatalf("at the cap must pass: %v", err)
	}
}

func TestLedgerPlanExclusionAndTenantIsolation(t *testing.T) {
	l, h := newLedger(t)
	own := req(wsA, "own", 900)
	if _, err := l.Reserve(bg, own); err != nil {
		t.Fatal(err)
	}
	ext := req(wsA, "ext", 100)
	ext.PlanCap, ext.PlanExclude = i64(100), []string{"own"}
	if _, err := l.Reserve(bg, ext); err != nil {
		t.Fatalf("own endpoint counted against the plan: %v", err)
	}
	ext.Chars = 1
	if _, err := l.Reserve(bg, ext); !errors.Is(err, translation.ErrPlanCap) {
		t.Fatalf("plan cap: %v", err)
	}
	other := req(wsB, "ext", 100)
	other.PlanCap = i64(100)
	if _, err := l.Reserve(bg, other); err != nil {
		t.Fatalf("B sees A's budget: %v", err)
	}
	if n := scalar(t, h, wsB, "SELECT count(*) FROM translation_usage"); n != 1 {
		t.Fatalf("B sees %d usage rows", n)
	}
}

func TestLedgerConcurrentReservationsNeverExceedTheCap(t *testing.T) {
	l, h := newLedger(t)
	var granted atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 24; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				r := req(wsA, []string{"x", "y", "z"}[g%3], 7)
				r.PlanCap = i64(500)
				if _, err := l.Reserve(bg, r); err == nil {
					granted.Add(7)
				} else if !errors.Is(err, translation.ErrPlanCap) {
					t.Error(err)
				}
			}
		}(g)
	}
	wg.Wait()
	total := used(t, h, wsA, "x") + used(t, h, wsA, "y") + used(t, h, wsA, "z")
	if total > 500 || total != granted.Load() || total < 497 {
		t.Fatalf("total %d granted %d (cap 500)", total, granted.Load())
	}
}

func TestLedgerCommitSettlesAndIsIdempotent(t *testing.T) {
	l, h := newLedger(t)
	res, _ := l.Reserve(bg, req(wsA, "a", 100))
	o := translation.Outcome{RequestID: "r1", Billed: 80, Requests: 1, CacheHits: 2, CacheHitChars: 30, CostMicros: i64(5)}
	var applied int
	for i := 0; i < 4; i++ {
		ok, err := l.Commit(bg, res, o)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			applied++
		}
	}
	if applied != 1 || used(t, h, wsA, "a") != 80 || scalar(t, h, wsA, "SELECT requests FROM translation_usage WHERE provider = 'a'") != 1 ||
		scalar(t, h, wsA, "SELECT cache_hit_chars FROM translation_usage WHERE provider = 'a'") != 30 ||
		scalar(t, h, wsA, "SELECT cost_micros FROM translation_usage WHERE provider = 'a'") != 5 {
		t.Fatalf("applied %d, chars %d", applied, used(t, h, wsA, "a"))
	}
	res2, _ := l.Reserve(bg, req(wsA, "a", 50))
	_, _ = l.Commit(bg, res2, translation.Outcome{RequestID: "r2", Failures: 1})
	if used(t, h, wsA, "a") != 80 || scalar(t, h, wsA, "SELECT failures FROM translation_usage WHERE provider = 'a'") != 1 {
		t.Fatal("failed call must give the reservation back and count a failure")
	}
}

func TestLedgerMonthsAreSeparateRows(t *testing.T) {
	l, h := newLedger(t)
	r := req(wsA, "a", 10)
	r.PlanCap = i64(10)
	_, _ = l.Reserve(bg, r)
	r.Month = month.AddDate(0, 1, 0)
	if _, err := l.Reserve(bg, r); err != nil {
		t.Fatalf("next month starts empty: %v", err)
	}
	if n := scalar(t, h, wsA, "SELECT count(*) FROM translation_usage"); n != 2 {
		t.Fatalf("rows = %d", n)
	}
}
