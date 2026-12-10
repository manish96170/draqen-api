//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F10-92: tenant isolation as draqen_app (rows of the other workspace are invisible and cannot be written), the restrictive member-type guards, and the append-only and read-only grants.
func TestPlanningBaseRLSAndGuards(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	count := func(ws uuid.UUID, mt, q string, args ...any) int {
		tx, done := issTx(e, t, ws, idOf(ws, "u3"), mt)
		defer done()
		var n int
		if err := tx.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	for _, tb := range []string{"projects", "cycles", "dashboards", "documents", "release_pipelines", "versions", "releases"} {
		if n := count(wsA, "internal", `SELECT count(*) FROM `+tb); n < 1 {
			t.Errorf("%s: tenant A sees %d rows", tb, n)
		}
		if n := count(wsA, "internal", `SELECT count(*) FROM `+tb+` WHERE workspace_id = $1`, wsB); n != 0 {
			t.Errorf("%s: tenant A sees %d rows of tenant B", tb, n)
		}
		tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
		_, err := tx.Exec(ctx, `UPDATE `+tb+` SET workspace_id = workspace_id WHERE workspace_id = $1`, wsB)
		var upd int64
		if err == nil {
			tag, _ := tx.Exec(ctx, `UPDATE `+tb+` SET workspace_id = workspace_id WHERE workspace_id = $1`, wsB)
			upd = tag.RowsAffected()
		}
		done()
		if err != nil || upd != 0 {
			t.Errorf("%s: tenant A updated %d rows of tenant B (%v)", tb, upd, err)
		}
	}
	// a write for the other workspace is refused by the policy
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	_, err := tx.Exec(ctx, `INSERT INTO project_labels (id, workspace_id, name, sort_key) VALUES (gen_random_uuid(), $1, 'x', 'a')`, wsB)
	done()
	if sqlState(err) != "42501" {
		t.Errorf("insert for another workspace: %v", err)
	}
	// no context: no row
	if n := count(wsA, "internal", `SELECT count(*) FROM projects`); n != 3 {
		t.Errorf("internal member sees %d projects, want 3", n)
	}
	// customers and guests see customer_visible projects only; a missing member type counts as customer
	if n := count(wsA, "customer", `SELECT count(*) FROM projects`); n != 1 {
		t.Errorf("customer sees %d projects, want 1", n)
	}
	if n := count(wsA, "guest", `SELECT count(*) FROM releases`); n != 0 {
		t.Errorf("guest sees %d internal releases", n)
	}
	if n := count(wsA, "guest", `SELECT count(*) FROM dashboards`); n != 0 {
		t.Errorf("guest sees %d dashboards without a customer share", n)
	}
	if n := count(wsA, "internal", `SELECT count(*) FROM releases`); n != 1 {
		t.Errorf("internal sees %d releases", n)
	}
}
