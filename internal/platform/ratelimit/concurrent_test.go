package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestConcurrentAdmitSettleFlushNeverOverAdmits(t *testing.T) {
	clk := clock.Fake(t0)
	st := newMem(clk)
	e := newEngine(t, clk, st, func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {500, 1_000_000}} })
	var ok atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if _, err := e.Admit(context.Background(), sub(wsA), getRoute, 2); err == nil {
					ok.Add(1)
					e.Settle(context.Background(), sub(wsA), 1, 2)
					e.Record(UsageEvent{Workspace: wsA, CredKind: "api_key", Endpoint: "GET /x", Cost: 1, Status: 200})
				}
				if i%10 == 0 {
					_ = e.Flush(context.Background())
				}
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 500 {
		t.Fatalf("admitted %d, want exactly 500 (one instance, no time passes)", ok.Load())
	}
	_ = e.Flush(context.Background())
	var total int64
	for _, r := range st.rows {
		total += r.Requests
	}
	if total != 500 {
		t.Fatalf("usage rows count %d requests, want 500", total)
	}
}

type multFake struct {
	n       int64
	limited bool
}

func (m multFake) Has(context.Context, uuid.UUID, string) bool            { return false }
func (m multFake) Limit(context.Context, uuid.UUID, string) (int64, bool) { return m.n, m.limited }
func (m multFake) Check(context.Context, uuid.UUID, string) error         { return nil }
func (m multFake) CheckLimit(context.Context, uuid.UUID, string, int64, int64) error {
	return nil
}
func (m multFake) Enum(context.Context, uuid.UUID, string) (string, bool) { return "", false }
func (m multFake) Invalidate(uuid.UUID)                                   {}

func TestEntitlementMultiplierAdapterFailsToOne(t *testing.T) {
	for _, c := range []struct {
		m    multFake
		want float64
	}{{multFake{5, true}, 5}, {multFake{0, true}, 1}, {multFake{10, false}, 1}, {multFake{-3, true}, 1}} {
		got, err := EntitlementMultiplier(c.m).Multiplier(context.Background(), wsA)
		if err != nil || got != c.want {
			t.Errorf("%+v: %v %v", c.m, got, err)
		}
	}
}
