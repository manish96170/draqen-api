package billing_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type rig struct {
	*fakes
	clk *clock.FakeClock
	svc *billing.SeatService
	n   int
}

func newRig(t *testing.T) *rig {
	t.Helper()
	f := newFakes()
	r := &rig{fakes: f, clk: clock.Fake(time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC))}
	svc, err := billing.NewSeatService(billing.SeatDeps{Counter: f, Settings: f, Store: f, Events: f, Jobs: f, Gauges: f, Clock: r.clk, NewID: r.id})
	if err != nil {
		t.Fatal(err)
	}
	r.svc = svc
	return r
}

func (r *rig) id() uuid.UUID {
	r.n++
	return uuid.MustParse("00000000-0000-7000-8000-" + time.Date(2000, 1, 1, 0, 0, r.n, 0, time.UTC).Format("150405") + "000000")
}

func (r *rig) jobDeps() billing.SeatJobDeps {
	return billing.SeatJobDeps{Svc: r.svc, Store: r.fakes, Subs: r.fakes, Config: r.fakes, Provider: r.fakes, Events: r.fakes, Runs: r.fakes, Clock: r.clk, NewID: r.id}
}
