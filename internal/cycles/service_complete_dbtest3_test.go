//go:build dbtest

package cycles_test

import (
	"sort"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/cycles"
)

// Acceptance of F11-03: 200 unfinished issues complete in the request under 800 ms (p95). One run per iteration on the real database, 20 samples.
func TestRULE_11_TwoHundredIssuesCompleteUnder800msP95(t *testing.T) {
	r := newRig(t, "q")
	r.seedIssues(t)
	svc, _ := r.completeSvc(t, &sqlMover{})
	ctx := r.actorCtx()
	var ds []time.Duration
	for i := 0; i < 20; i++ {
		c := r.insertAt(t, i)
		r.bulk(t, c.ID, cycles.SyncLimit, 0)
		start := time.Now()
		res, err := r.completeOnce(ctx, svc, c.ID, cycles.CompleteInput{DefaultAction: cycles.ActionBacklog})
		ds = append(ds, time.Since(start))
		if err != nil || res.Job != nil || res.Summary.MovedToBacklog != cycles.SyncLimit {
			t.Fatalf("%v %+v", err, res)
		}
	}
	sort.Slice(ds, func(a, b int) bool { return ds[a] < ds[b] })
	p95 := ds[len(ds)*95/100-1]
	t.Logf("200 issues: min %v p50 %v p95 %v max %v", ds[0], ds[len(ds)/2], p95, ds[len(ds)-1])
	if p95 > 800*time.Millisecond {
		t.Fatalf("p95 %v", p95)
	}
}

// insertAt makes the i-th cycle of a series that all started before now (the rig clock is at day 30) and do not overlap.
func (r *rig) insertAt(t *testing.T, i int) cycles.Cycle {
	t.Helper()
	return r.insert(t, r.team, i+1, -400+i*10, 7, 0)
}
