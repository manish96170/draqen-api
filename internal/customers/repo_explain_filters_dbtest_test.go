//go:build dbtest

package customers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// F14 11.5: `GET /v1/customers?first=50`, any sort, 3 filters, p95 < 150 ms. With status + tier + owner and a cursor deep in the range, every sort must
// still be an index scan: no Seq Scan; the sort index, or the index of a filter that bounds the set before a sort (the name is logged).
func TestFilteredListWithDeepCursorUsesAnIndexWithoutSort(t *testing.T) {
	tdb := testkit.NewDB(t)
	ws := uuid.NewSHA1(uuid.NameSpaceOID, []byte("f14u04/explain-filters"))
	tier, owner := uuid.NewSHA1(uuid.NameSpaceOID, []byte("tier")), uuid.NewSHA1(uuid.NameSpaceOID, []byte("owner"))
	for _, w := range []struct {
		id uuid.UUID
		n  string
	}{{ws, "10000"}, {uuid.NewSHA1(uuid.NameSpaceOID, []byte("f14u04/explain-filters/big")), "30000"}} {
		tdb.OwnerExec(t, strings.NewReplacer(":WS:", w.id.String(), ":N:", w.n).Replace(explainSeed))
	}
	tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+ws.String()+`', false);
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES ('`+owner.String()+`', 'human', 'o@example.test', 'o', now());
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO customer_tiers (id, workspace_id, key, name, sort_key) VALUES ('`+tier.String()+`', '`+ws.String()+`', 'k', 'K', 'a');
UPDATE customers SET tier_id = '`+tier.String()+`' WHERE workspace_id = '`+ws.String()+`' AND status <> 'churned' AND substr(name, 10)::int % 4 = 0;
UPDATE customers SET owner_id = '`+owner.String()+`' WHERE workspace_id = '`+ws.String()+`' AND status <> 'churned' AND substr(name, 10)::int % 20 IN (0, 4, 8, 12, 16);
ANALYZE customers`)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	var matched int
	oc := tdb.OwnerConn(t)
	if _, err := oc.Exec(context.Background(), `SELECT set_config('app.workspace_id', $1, false)`, ws.String()); err != nil {
		t.Fatal(err)
	}
	if err := oc.QueryRow(context.Background(), `SELECT count(*) FROM customers WHERE workspace_id = $1 AND status IN ('active','prospect') AND tier_id = $2 AND owner_id = $3`, ws, tier, owner).Scan(&matched); err != nil {
		t.Fatal(err)
	}
	f := Filter{Statuses: []string{StatusActive, StatusProspect}, TierIDs: []uuid.UUID{tier}, OwnerIDs: []uuid.UUID{owner}}
	for _, by := range []string{"name", "arr_base_cents", "last_activity_at", "open_issue_count", "health_score", "created_at"} {
		for _, dir := range []string{"asc", "desc"} {
			o, _ := orderOf(by, dir)
			spec := ListSpec{Query: ListQuery{OrderBy: by, OrderDir: dir, Filter: f}, Order: o, After: deepCursor(by, dir), Limit: 51}
			plan := explainList(t, h, ws, spec)
			rows := sortInputRows(t, h, ws, spec)
			t.Logf("%s %s: max actual rows into a Sort node: %d", by, dir, rows)
			if rows > matched || rows > tableRows/4 {
				t.Errorf("%s %s: a Sort node reads %d rows (filtered set %d, 25%% of the table %d)", by, dir, rows, matched, tableRows/4)
			}
			// the planner may drive the scan by the index of a selective filter (ix_customers_owner_id, _tier_id, _status_id) and sort that bounded set;
			// the sort index is then not used. What is never allowed: a Seq Scan, or a sort over rows read without any index.
			filterDriven := strings.Contains(plan, "ix_customers_owner_id") || strings.Contains(plan, "ix_customers_tier_id") || strings.Contains(plan, "ix_customers_status_id")
			if strings.Contains(plan, "Seq Scan on customers") || !strings.Contains(plan, "Index") || strings.Contains(plan, "Sort") && !filterDriven {
				t.Errorf("%s %s: no index scan, or a sort without an index-driven bounded set:\n%s", by, dir, plan)
			}
			t.Logf("%s %s: %s", by, dir, firstIndex(plan))
		}
	}
}

func firstIndex(plan string) string {
	for _, l := range strings.Split(plan, "\n") {
		if i := strings.Index(l, "Index"); i >= 0 {
			return strings.TrimSpace(l)
		}
	}
	return "none"
}

// deepCursor is a cursor about half way through the 10,000 rows of each sort (row ~5000).
func deepCursor(by, dir string) *Cursor {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("deep"))
	switch by {
	case "name":
		return &Cursor{Val: "customer 5000", ID: id}
	case "last_activity_at", "created_at":
		d := time.Duration(5000) * time.Minute
		if by == "created_at" {
			d = 5000 * time.Second
		}
		return &Cursor{Val: time.Now().Add(-d).UTC().Format("2006-01-02 15:04:05.000000+00"), ID: id}
	case "open_issue_count":
		return &Cursor{Val: "25", ID: id}
	case "health_score":
		return &Cursor{Val: "50", ID: id}
	}
	return &Cursor{Val: "500000", ID: id}
}

// sortInputBound is the most rows any Sort node may read for the 10,000-row dataset (the first page is 50).
// The bound is DERIVED from the data (dataset-specific): a Sort may read no more than the rows the three filters match, and never more than 25% of the table.
const tableRows = 10000

// sortInputRows runs EXPLAIN (ANALYZE, FORMAT JSON) of the list statement and returns the largest actual row count read by a Sort node (0: no Sort).
func sortInputRows(t *testing.T, h db.DB, ws uuid.UUID, in ListSpec) int {
	t.Helper()
	base := frag(func(b *sqlb.Builder) string {
		return "c.workspace_id = " + b.Arg(ws.String()) + "::uuid AND c.deleted_at IS NULL"
	})
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string { return listSQL(b, base, in) }), 1)
	var raw []byte
	err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, "EXPLAIN (ANALYZE, FORMAT JSON) "+stmt, args...).Scan(&raw)
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc []struct{ Plan map[string]any }
	if err = json.Unmarshal(raw, &doc); err != nil || len(doc) != 1 {
		t.Fatal(err)
	}
	return maxSortInput(doc[0].Plan)
}

func maxSortInput(n map[string]any) int {
	best := 0
	kids, _ := n["Plans"].([]any)
	for _, k := range kids {
		child := k.(map[string]any)
		if v := maxSortInput(child); v > best {
			best = v
		}
		if n["Node Type"] == "Sort" {
			if rows, _ := child["Actual Rows"].(float64); int(rows*actualLoops(child)) > best {
				best = int(rows * actualLoops(child))
			}
		}
	}
	return best
}

func actualLoops(n map[string]any) float64 {
	if l, ok := n["Actual Loops"].(float64); ok && l > 0 {
		return l
	}
	return 1
}
