package engine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// BenchmarkCheckChangeWarm is the p95 < 5 ms target of F06-03 with a warm cache and the database fakes at zero cost: it measures the engine's
// own work (cache lookups, edge pick, ACL fold, gate hand-off). The two database round trips of a real call (the epoch read and the status
// lock) are measured in BenchmarkCheckChangeDB (dbtest). Nothing here asserts time.
func BenchmarkCheckChangeWarm(b *testing.B) {
	for _, n := range []int{10, 30} {
		b.Run(map[int]string{10: "10statuses", 30: "30statuses"}[n], func(b *testing.B) {
			r, from, to := benchRig(b, n)
			in := move(from, to, userQA)
			ctx := context.Background()
			b.ReportAllocs()
			for b.Loop() {
				d, err := r.svc.CheckChange(ctx, r.q, in)
				if err != nil || !d.Allowed {
					b.Fatalf("%+v %v", d, err)
				}
			}
		})
	}
}

func BenchmarkAllowedMovesWarm(b *testing.B) {
	r, from, _ := benchRig(b, 30)
	in := engine.MovesInput{TeamID: team, IssueTypeID: typ, FromStatusID: &from, Actor: actor(userQA)}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.svc.AllowedMoves(ctx, r.q, in); err != nil {
			b.Fatal(err)
		}
	}
}

func benchRig(b *testing.B, n int) (*rig, uuid.UUID, uuid.UUID) {
	b.Helper()
	sts := make([]*engine.Status, n)
	ids := make([]uuid.UUID, n)
	var edges []*engine.Edge
	for i := range n {
		ids[i] = id("bs" + string(rune('a'+i)))
		sts[i] = status(ids[i], "s", "started", string(rune('a'+i)), i == 0)
	}
	for i := 1; i < n; i++ {
		edges = append(edges, edge("be"+string(rune('a'+i)), &ids[0], ids[i], true, allow("role", roleQA), allow("group", grp), deny("role", roleDev)))
		edges = append(edges, edge("bw"+string(rune('a'+i)), nil, ids[i], false))
	}
	r := newRig(&testing.T{}, "strict")
	r.repo.snap = func() *engine.Snapshot { return engine.NewSnapshot(wf, 0, sts, edges) }
	r.repo.locked = map[uuid.UUID]uuid.UUID{}
	for _, s := range ids {
		r.repo.locked[s] = wf
	}
	return r, ids[0], ids[n-1]
}
