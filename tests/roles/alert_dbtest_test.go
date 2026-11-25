//go:build dbtest

package roles

import (
	"context"
	"fmt"
	"testing"
)

const lagAlertInsert = `INSERT INTO outbox (id, created_at, workspace_id, sync_id, seq, type, entity_type, entity_id, ordering_key, topics, envelope, idempotency_key)
 VALUES (gen_random_uuid(), now(), %s, NULL, 0, '%s', 'system', gen_random_uuid(), 'k', '{events-config}', '{"lag_s": 700}', 'alert-%s')`

// The relay (PR #46) raises system.outbox_lag_alert as an instance event: system INSERT is allowed for exactly that, with no workspace.
func TestSystemMayInsertOnlyTheLagAlertIntoOutbox(t *testing.T) {
	e := setup(t)
	e.seed(t)
	ctx := context.Background()
	sys := e.conn(t, "draqen_system", "draqen")
	ins := func(ws, typ, key string) error {
		_, err := sys.Exec(ctx, sprintf(lagAlertInsert, ws, typ, key))
		return err
	}
	for _, g := range gucStates {
		resetGUC(t, sys)
		if _, err := sys.Exec(ctx, g.sql); err != nil {
			t.Fatal(err)
		}
		if err := ins("NULL", "system.outbox_lag_alert", "ok-"+g.name); err != nil {
			t.Errorf("GUC %s: the lag alert insert failed: %v", g.name, err)
		}
		for _, c := range [][3]string{
			{"'" + wsB.String() + "'", "system.outbox_lag_alert", "b"}, {"'" + wsA.String() + "'", "system.outbox_lag_alert", "a"},
			{"NULL", "issue.created", "t1"}, {"NULL", "system.something_else", "t2"},
		} {
			if err := ins(c[0], c[1], c[2]+"-"+g.name); sqlState(err) != "42501" {
				t.Errorf("GUC %s: system inserted %v: %v", g.name, c, err)
			}
		}
	}
	resetGUC(t, sys)
	if _, err := sys.Exec(ctx, `SELECT envelope FROM outbox`); sqlState(err) != "42501" {
		t.Errorf("INSERT of the envelope must not make it readable: %v", err)
	}
	if _, err := sys.Exec(ctx, `DELETE FROM outbox`); sqlState(err) != "42501" {
		t.Errorf("system role deleted outbox rows: %v", err)
	}
	if _, err := e.conn(t, "draqen_app", "draqen").Exec(ctx, sprintf(lagAlertInsert, "NULL", "system.outbox_lag_alert", "app")); err == nil {
		t.Error("the app role must not insert nil-workspace outbox rows")
	}
}

func sprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }
