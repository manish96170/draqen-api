package storetest

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

func rollback(t *testing.T, e Env) {
	k := key(wsA(), "r")
	add(t, e.Store, k, 1, 2, "")
	e.SetNow(T0.Add(-time.Hour))
	if got := level(t, e.Store, k, 2); got != 1 {
		t.Fatalf("a clock that steps back changed the level to %v", got)
	}
	e.SetNow(T0)
	if got := level(t, e.Store, k, 2); got < 0.99 {
		t.Fatalf("the same interval was refilled twice: %v", got)
	}
}

func usageUpsert(t *testing.T, e Env) {
	cred := ids.New()
	row := func(ws uuid.UUID, hour time.Time, req, cost, max, thr, errs int64, b string) ratelimit.UsageRow {
		return ratelimit.UsageRow{Workspace: ws, Hour: hour, CredKind: "api_key", CredID: cred, Endpoint: "GET /x", Requests: req, Cost: cost, MaxCost: max, Throttled: thr, Errors: errs, Batch: b}
	}
	rows := []ratelimit.UsageRow{
		row(wsA(), T0.Add(10*time.Minute), 2, 10, 7, 1, 0, "a"), row(wsA(), T0.Add(50*time.Minute), 3, 5, 9, 0, 2, "a"),
		row(wsA(), T0.Add(time.Hour), 1, 1, 1, 0, 0, "a"), row(wsB(), T0, 1, 1, 1, 0, 0, "a"),
	}
	if err := e.Store.AddUsage(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]map[time.Time]ratelimit.UsageRow{wsA(): {}, wsB(): {}}
	for _, r := range e.Rows() {
		got[r.Workspace][r.Hour] = r
	}
	a := got[wsA()][T0]
	if len(e.Rows()) != 3 || a.Requests != 5 || a.Cost != 15 || a.MaxCost != 9 || a.Throttled != 1 || a.Errors != 2 {
		t.Fatalf("rows of one (workspace, hour, credential, endpoint) merge by sum and max; tenants and hours stay apart: %+v", e.Rows())
	}
}

func shape(t *testing.T, e Env) {
	if m, err := e.Store.Merge(context.Background(), nil); err != nil || len(m) != 0 {
		t.Fatalf("empty input: %v %v", m, err)
	}
	ds := []ratelimit.Delta{{Key: key(wsA(), "1"), Cost: 1, Capacity: 10}, {Key: key(wsA(), "2"), Cost: 2, Capacity: 10}, {Key: key(wsB(), "1"), Cost: 3, Capacity: 10}}
	m, err := e.Store.Merge(context.Background(), ds)
	if err != nil || len(m) != 3 {
		t.Fatalf("one Merged per Delta: %v %v", m, err)
	}
	for i := range ds {
		if m[i].Key != ds[i].Key || m[i].Level != ds[i].Cost {
			t.Fatalf("result %d out of order or wrong: %+v", i, m[i])
		}
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1)} {
		if _, err := e.Store.Merge(context.Background(), []ratelimit.Delta{{Key: key(wsA(), "n"), Cost: bad, Capacity: 10}}); err == nil {
			t.Fatalf("cost %v accepted", bad)
		}
	}
}
