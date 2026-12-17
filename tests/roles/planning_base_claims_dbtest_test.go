//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F10-92: the claim functions of the scheduler (draqen_system only).
func TestPlanningBaseClaimFunctions(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	// the claim functions: draqen_system only, workspace and id only, argument checks
	suLit(t, su, `INSERT INTO saved_views (id, workspace_id, entity_type, scope, owner_id, name, sort_key) VALUES (md5($1 || 'sv')::uuid, $1, 'issue', 'personal', md5($1 || 'u3')::uuid, 'v', 'a');
	  INSERT INTO saved_view_subscriptions (id, workspace_id, saved_view_id, user_id, next_check_at) VALUES (md5($1 || 'sub')::uuid, $1, md5($1 || 'sv')::uuid, md5($1 || 'u3')::uuid, now() - interval '1 hour')`, wsA)
	sys := e.conn(t, "draqen_system", "draqen")
	rows, err := sys.Query(ctx, `SELECT * FROM planning.claim_due_view_subscriptions(10)`)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for rows.Next() {
		var w, id uuid.UUID
		if err := rows.Scan(&w, &id); err != nil || w != wsA || id != idOf(wsA, "sub") {
			t.Errorf("claim returned %v %v (%v)", w, id, err)
		}
		n++
	}
	rows.Close()
	if n != 1 {
		t.Errorf("claimed %d subscriptions, want 1", n)
	}
	rows, _ = sys.Query(ctx, `SELECT * FROM planning.claim_due_view_subscriptions(10)`)
	n = 0
	for rows.Next() {
		n++
	}
	rows.Close()
	if n != 0 {
		t.Errorf("the lease did not hold: %d rows claimed again", n)
	}
	_, err = sys.Exec(ctx, `SELECT * FROM planning.claim_due_view_subscriptions(0)`)
	expectRefused(t, "claim limit", err, "22023")
	for _, fn := range []string{"planning.claim_due_view_subscriptions(1)", "planning.claim_due_schedules(1)", "planning.claim_idle_rooms(1, 60, 'x')", "planning.claim_due_kb_publications(1)"} {
		for _, role := range []string{"draqen_app", "draqen_worker", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
			c := e.conn(t, role, "draqen")
			_, err := c.Exec(ctx, `SELECT * FROM `+fn)
			expectRefused(t, role+" calls "+fn, err, "42501")
		}
		if _, err := sys.Exec(ctx, `SELECT * FROM `+fn); err != nil {
			t.Errorf("system calls %s: %v", fn, err)
		}
	}
}
