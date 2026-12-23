//go:build dbtest

package customers

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// The unit row: groups < 20 ms at 10k customers. The HARD checks are the plan shape (hashed aggregate, no sort) and
// the execution time of the real statement measured by the server (EXPLAIN ANALYZE, no network, p95 of 21 runs) against 20 ms; the service-level 50 ms
// endpoint budget is asserted by TestGroupsP95At10kUnderBudgetAndPlan.
func TestGroupsPlanAndExecutionUnderTheUnitRowBudget(t *testing.T) {
	tdb := testkit.NewDB(t)
	ws := uuid.NewSHA1(uuid.NameSpaceOID, []byte("f14u05/groups-explain"))
	tdb.OwnerExec(t, strings.NewReplacer(":WS:", ws.String(), ":N:", "10000").Replace(explainSeed))
	tdb.OwnerExec(t, "ANALYZE customers")
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	base := frag(func(b *sqlb.Builder) string {
		return "c.workspace_id = " + b.Arg(ws.String()) + "::uuid AND c.deleted_at IS NULL"
	})
	for _, by := range []string{"tier", "owner", "status", "health_band"} {
		g := groupExpr[by]
		stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
			where := append([]string{base.Write(b)}, listFilters(b, ListSpec{})...)
			return "SELECT " + g[0] + ", min(" + g[1] + "), count(*) FROM customers c " + g[2] + " WHERE " + strings.Join(where, " AND ") + " GROUP BY " + g[0]
		}), 1)
		took, plan := explainRuns(t, h, ws, stmt, args)
		if strings.Contains(plan, "Sort") || strings.Contains(plan, "SubPlan 1") {
			t.Errorf("%s: unexpected plan shape:\n%s", by, plan)
		}
		slices.Sort(took)
		p95 := took[len(took)*95/100]
		t.Logf("%s: plan uses an index: %v, p95 execution %.2f ms", by, strings.Contains(plan, "Index"), p95)
		if p95 > 20 {
			t.Errorf("%s: execution p95 %.2f ms over the 20 ms unit-row budget:\n%s", by, p95, plan)
		}
	}
}

// explainRuns runs EXPLAIN ANALYZE of the statement 21 times and returns the server execution times (ms) and the last plan.
func explainRuns(t *testing.T, h db.DB, ws uuid.UUID, stmt string, args []any) (took []float64, plan string) {
	t.Helper()
	for i := 0; i < 21; i++ {
		plan = ""
		err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
			rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, FORMAT TEXT) "+stmt, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var line string
				if err = rows.Scan(&line); err != nil {
					return err
				}
				plan += line + "\n"
				var ms float64
				if _, e := fmtSscan(line, &ms); e == nil {
					took = append(took, ms)
				}
			}
			return rows.Err()
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return took, plan
}
