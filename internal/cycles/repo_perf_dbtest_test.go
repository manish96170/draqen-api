//go:build dbtest

package cycles_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// The F11-01 acceptance "list keyset p95 target met on a 10k cycles fixture". A p95 needs a quiet machine and a bench run; this test pins what
// is stable on any machine: the plan walks ix_cycles_team_list in index order (no Sort node, no sequential scan) and a page deep in the 10k rows
// returns within a loose bound. The p95 target itself (list cycles p95 < 150 ms at 5k per cycle, F11 section 11) is a bench target, see the PR.
const perfSeed = `
SELECT set_config('app.workspace_id', ':WS:', false);
INSERT INTO cycles (id, workspace_id, team_id, number, starts_at, ends_at, cooldown_ends_at)
  SELECT md5(':WS:' || 'pc' || g)::uuid, ':WS:', ':T:', g, '2000-01-03'::timestamptz + (g || ' days')::interval,
         '2000-01-03'::timestamptz + (g || ' days')::interval + interval '1 day', '2000-01-03'::timestamptz + (g || ' days')::interval + interval '1 day'
  FROM generate_series(1, 10000) g;
ANALYZE cycles;
`

func TestListKeysetUsesIndexOn10kCycles(t *testing.T) {
	r := newRig(t, "p")
	r.tdb.OwnerExec(t, strings.NewReplacer(":WS:", r.ws.String(), ":T:", r.team.String()).Replace(perfSeed))
	var cur string
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		pg, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, First: 250})
		if err != nil || len(pg.Nodes) != 250 || !pg.HasNext {
			t.Fatalf("first page: %v %d", err, len(pg.Nodes))
		}
		cur = pg.EndCursor
		plan := explain(t, ctx, q, r, pg.Nodes[249])
		if !strings.Contains(plan, "ix_cycles_team_list") || strings.Contains(plan, "Seq Scan") || strings.Contains(plan, "Sort") {
			t.Fatalf("plan does not walk the list index in order:\n%s", plan)
		}
		return nil
	})
	var worst time.Duration
	r.tx(t, func(ctx context.Context, q db.Querier) error {
		after := cur
		for i := 0; i < 38; i++ { // pages 2..39: 9750 rows keyset-walked
			s := time.Now() //nolint:forbidigo // test timing only
			pg, err := r.store.List(ctx, q, r.ws, cycles.ListQuery{TeamID: r.team, First: 250, After: after})
			if d := time.Since(s); d > worst { //nolint:forbidigo
				worst = d
			}
			if err != nil || len(pg.Nodes) == 0 {
				t.Fatalf("page %d: %v", i+2, err)
			}
			after = pg.EndCursor
		}
		return nil
	})
	t.Logf("slowest keyset page of 250 on 10k cycles: %v", worst)
	if worst > 2*time.Second {
		t.Fatalf("keyset page took %v, loose bound 2s", worst)
	}
}

func explain(t *testing.T, ctx context.Context, q db.Querier, r *rig, last cycles.Cycle) string {
	t.Helper()
	rows, err := q.Query(ctx, "EXPLAIN "+cycles.ListSQLForTest, r.ws, r.team, r.clk.Now(), nil, last.StartsAt, last.ID, 251)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		sb.WriteString(line + "\n")
	}
	return sb.String()
}
