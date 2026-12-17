//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// F14-U-01: customers and guests (member type sessions of draqen_app) cannot insert, and an internal UPDATE touches updated_at.
func TestF14CustomerProjectsGuardAndTouch(t *testing.T) {
	e := setup(t)
	e.cpFixture(t)
	su := e.conn(t, "postgres", "draqen")
	old := `INSERT INTO customer_projects (id, workspace_id, customer_id, project_id, updated_at) VALUES (gen_random_uuid(), '` + wsA.String() + `', md5('` + wsA.String() + `cu1')::uuid, md5('` + wsA.String() + `pa')::uuid, now() - interval '1 day')`
	runIdTries(t, su, []idTry{{"link with an old updated_at", old, ""}})
	for _, mt := range []string{"customer", "guest"} {
		tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), mt)
		_, err := tx.Exec(context.Background(), cpRow(wsA, "cu2", "pb"))
		done()
		if sqlState(err) != "42501" {
			t.Errorf("%s insert: %v", mt, err)
		}
	}
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	defer done()
	var fresh bool
	if err := tx.QueryRow(context.Background(), `UPDATE customer_projects SET linked_by_id = linked_by_id RETURNING updated_at > now() - interval '1 hour'`).Scan(&fresh); err != nil || !fresh {
		t.Errorf("updated_at not touched: %v %v", fresh, err)
	}
}
