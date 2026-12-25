package visibility

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

func benchSetup(tb testing.TB) (Composer, *fakeQ, archetype) {
	c, _ := newTestComposer(tb, newWorld(archetypes()), "org")
	return c, &fakeQ{teams: baseTeams()}, arche("label_deny")
}

// BenchmarkCompose is the whole Compose with warm memos (plan and actor context); BenchmarkRender is the compile of the fragment text.
func BenchmarkCompose(b *testing.B) {
	c, q, a := benchSetup(b)
	ctx, req := txCtx(q, usr(a.n), epA), Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List}
	_, _ = c.Compose(ctx, q, req)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := c.Compose(ctx, q, req); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRender(b *testing.B) {
	c, q, a := benchSetup(b)
	got, err := c.Compose(txCtx(q, usr(a.n), epA), q, Request{Actor: a.actor(), Atom: "issue.read", Entity: "issue", Alias: "i", Mode: List})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sqlb.Bind(got.Predicate(), 1)
	}
}

// TestCompileCost holds the budget of F00-U11: at most 0.003 ms per request for the compile of the fragment (warm memos). Skipped under
// the race detector, which inflates timings by an order of magnitude.
func TestCompileCost(t *testing.T) {
	if raceOn {
		t.Skip("timing budget is measured without -race")
	}
	r := testing.Benchmark(BenchmarkRender)
	t.Logf("render: %d ns/op, %d allocs/op", r.NsPerOp(), r.AllocsPerOp())
	if r.NsPerOp() > 3000 {
		t.Fatalf("render %d ns/op exceeds 0.003 ms", r.NsPerOp())
	}
	c := testing.Benchmark(BenchmarkCompose)
	t.Logf("compose (warm memos, includes authz.Plan memo hit): %d ns/op, %d allocs/op", c.NsPerOp(), c.AllocsPerOp())
	if c.NsPerOp() > 20000 {
		t.Fatalf("compose %d ns/op is an order of magnitude over budget", c.NsPerOp())
	}
}
