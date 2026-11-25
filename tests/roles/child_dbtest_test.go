//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// Partitions have FORCE RLS and no policy of their own: direct access to a child is closed for the system role under every GUC state.
func TestSystemCannotUseChildPartitionsDirectly(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		for _, child := range []string{"consumer_inbox_default", "consumer_inbox_2026_12_01"} {
			var n int
			if err := sys.QueryRow(ctx, `SELECT count(*) FROM `+child).Scan(&n); err != nil || n != 0 {
				t.Errorf("GUC %s: system reads %d rows of %s directly (%v)", g.name, n, child, err)
			}
			if _, err := sys.Exec(ctx, `INSERT INTO `+child+` (consumer, event_id, workspace_id, processed_at) VALUES ('x', gen_random_uuid(), `+"'"+wsB.String()+"'"+`, '2026-12-01 10:00+00')`); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system inserted into %s directly: %v", g.name, child, err)
			}
		}
		var seen int
		if err := sys.QueryRow(ctx, `SELECT count(*) FROM outbox_default`).Scan(&seen); err != nil || seen != 0 {
			t.Errorf("GUC %s: system reads %d rows of outbox_default directly (%v)", g.name, seen, err)
		}
		for _, q := range []string{`DELETE FROM outbox_default`, `UPDATE outbox_default SET relayed_at = now()`} {
			tag, err := sys.Exec(ctx, q)
			if err != nil && sqlState(err) != "42501" {
				t.Errorf("GUC %s: %q: %v", g.name, q, err)
			}
			if err == nil && tag.RowsAffected() != 0 {
				t.Errorf("GUC %s: %q touched %d rows of a child directly", g.name, q, tag.RowsAffected())
			}
		}
	}
}
