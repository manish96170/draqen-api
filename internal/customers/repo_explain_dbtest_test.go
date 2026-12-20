//go:build dbtest

package customers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// F14 8.2 and the row's acceptance: the list of the six sorts, in both directions, must be served by the named ix_customers_* index. 10,000 customers are
// seeded in the workspace under test (and 30,000 in a neighbour, as in production), the table is analysed and the REAL list statement (listSQL as the
// store builds it, with the base predicate the composer gives a workspace-wide internal grant) is explained. The assertion is the index NAME in the plan.
const explainSeed = `SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO customers (id, workspace_id, name, slug, status, health_score, health_band, last_activity_at, open_issue_count, arr_cents, currency, arr_base_cents, created_at)
SELECT md5(':WS:' || 'e' || g)::uuid, ':WS:', 'Customer ' || g, 'c-' || g, (ARRAY['active','prospect','churned'])[1 + g % 3],
  CASE WHEN g % 4 = 0 THEN NULL ELSE g % 101 END, 'good', CASE WHEN g % 4 = 0 THEN NULL ELSE now() - (g || ' minutes')::interval END, g % 50,
  CASE WHEN g % 5 = 0 THEN NULL ELSE g * 100 END, CASE WHEN g % 5 = 0 THEN NULL ELSE 'USD' END, CASE WHEN g % 5 = 0 THEN NULL ELSE g * 100 END,
  now() - (g || ' seconds')::interval
FROM generate_series(1, :N:) g;
ANALYZE customers;`

func explainList(t *testing.T, h db.DB, ws uuid.UUID, in ListSpec) string {
	t.Helper()
	base := frag(func(b *sqlb.Builder) string {
		return "c.workspace_id = " + b.Arg(ws.String()) + "::uuid AND c.deleted_at IS NULL"
	})
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string { return listSQL(b, base, in) }), 1)
	var plan strings.Builder
	err := h.WithTx(context.Background(), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		rows, err := tx.Query(ctx, "EXPLAIN "+stmt, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err = rows.Scan(&line); err != nil {
				return err
			}
			plan.WriteString(line + "\n")
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

func TestListUsesTheNamedIndexOfEachSort(t *testing.T) {
	tdb := testkit.NewDB(t)
	ws := uuid.NewSHA1(uuid.NameSpaceOID, []byte("f14u04/explain"))
	for _, w := range []struct {
		id uuid.UUID
		n  string
	}{{ws, "10000"}, {uuid.NewSHA1(uuid.NameSpaceOID, []byte("f14u04/explain/big")), "30000"}} {
		tdb.OwnerExec(t, strings.NewReplacer(":WS:", w.id.String(), ":N:", w.n).Replace(explainSeed))
	}
	tdb.OwnerExec(t, "ANALYZE customers")
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	want := map[[2]string]string{
		{"name", "asc"}:              "ix_customers_lower_name_id",
		{"name", "desc"}:             "ix_customers_lower_name_id",
		{"arr_base_cents", "desc"}:   "ix_customers_arr_base_cents_id",
		{"arr_base_cents", "asc"}:    "ix_customers_arr_base_cents_asc_id",
		{"last_activity_at", "desc"}: "ix_customers_last_activity_at_id",
		{"last_activity_at", "asc"}:  "ix_customers_last_activity_at_asc_id",
		{"open_issue_count", "desc"}: "ix_customers_open_issue_count_id",
		{"open_issue_count", "asc"}:  "ix_customers_open_issue_count_id",
		{"health_score", "asc"}:      "ix_customers_health_score_id",
		{"health_score", "desc"}:     "ix_customers_health_score_desc_id",
		{"created_at", "desc"}:       "ix_customers_created_at_id",
		{"created_at", "asc"}:        "ix_customers_created_at_id",
	}
	for k, idx := range want {
		o, ok := orderOf(k[0], k[1])
		if !ok {
			t.Fatalf("%v: no such order", k)
		}
		for _, cursor := range []*Cursor{nil, midCursor(k[0])} {
			spec := ListSpec{Query: ListQuery{OrderBy: k[0], OrderDir: k[1]}, Order: o, After: cursor, Limit: 51}
			plan := explainList(t, h, ws, spec)
			if !strings.Contains(plan, idx) {
				t.Errorf("%v (cursor %v): the plan does not use %s:\n%s", k, cursor != nil, idx, plan)
			}
			if strings.Contains(plan, "Seq Scan on customers") || strings.Contains(plan, "Sort") {
				t.Errorf("%v (cursor %v): sequential scan or sort:\n%s", k, cursor != nil, plan)
			}
		}
	}
}

// midCursor is a cursor in the middle of the key range of each sort.
func midCursor(by string) *Cursor {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("mid"))
	switch by {
	case "name":
		return &Cursor{Val: "customer 5000", ID: id}
	case "last_activity_at", "created_at":
		return &Cursor{Val: time.Now().Add(-3 * time.Hour).UTC().Format("2006-01-02 15:04:05.000000+00"), ID: id}
	}
	return &Cursor{Val: "25", ID: id}
}
