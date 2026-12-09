//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func epochOf(t testing.TB, e *env, ws, subject uuid.UUID) int64 {
	t.Helper()
	var n int64
	err := e.conn(t, "postgres", "draqen").QueryRow(context.Background(), `SELECT coalesce((SELECT authz_epoch FROM authz_epochs WHERE workspace_id = $1 AND subject_id = $2), 0)`, ws, subject).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// serviceBump is the statement of internal/platform/authzepoch (rolesSQL): the service raises the workspace row before the backstop trigger fires.
const serviceBump = `INSERT INTO authz_epochs (workspace_id, subject_id) VALUES ($1::uuid, '00000000-0000-0000-0000-000000000000'::uuid) ON CONFLICT (workspace_id, subject_id) DO UPDATE SET authz_epoch = authz_epochs.authz_epoch + 1`

// commitAs runs stmts as draqen_app in the context of ws and commits (the backstop is a deferred trigger: it fires at COMMIT).
func commitAs(t testing.TB, e *env, ws uuid.UUID, stmts ...string) error {
	t.Helper()
	ctx := context.Background()
	tx, done := idTx(e, t, ws, idOf(ws, "u1"), true, false)
	defer done()
	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s, ws); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// F02-48 (3.1.2): trg_bump_authz_version raises the roles epoch for a change of roles and the member epoch for a change of one member, once per transaction, at commit,
// after the service (a row the service raised is not raised again), and a rollback raises nothing.
func TestIdentityAuthzVersionBackstop(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	nilID := uuid.Nil
	u3 := idOf(wsA, "u3")
	base, baseU3, baseB := epochOf(t, e, wsA, nilID), epochOf(t, e, wsA, u3), epochOf(t, e, wsB, nilID)
	if base == 0 || baseU3 == 0 {
		t.Fatalf("the fixture inserts raise the epochs of their own transactions: roles %d, member %d", base, baseU3)
	}
	chg := `UPDATE roles SET description = 'x' WHERE workspace_id = $1 AND id = ` + `md5($1::text || 'r_dev')::uuid`
	if err := commitAs(t, e, wsA, chg, chg); err != nil {
		t.Fatal(err)
	}
	if n := epochOf(t, e, wsA, nilID); n != base+1 {
		t.Errorf("two role updates in one transaction: roles epoch %d, want %d", n, base+1)
	}
	if err := commitAs(t, e, wsA, chg); err != nil || epochOf(t, e, wsA, nilID) != base+2 {
		t.Errorf("next transaction: epoch %d (%v), want %d", epochOf(t, e, wsA, nilID), err, base+2)
	}
	if err := commitAs(t, e, wsA, serviceBump, chg); err != nil || epochOf(t, e, wsA, nilID) != base+3 {
		t.Errorf("service first, trigger second: epoch %d (%v), want %d (raised once)", epochOf(t, e, wsA, nilID), err, base+3)
	}
	if n := epochOf(t, e, wsB, nilID); n != baseB {
		t.Errorf("workspace B epoch %d, want %d", n, baseB)
	}
	// a member change raises the member row only; a role-level change leaves it alone
	if err := commitAs(t, e, wsA, `UPDATE workspace_members SET status = 'suspended' WHERE workspace_id = $1 AND user_id = md5($1::text || 'u3')::uuid`); err != nil {
		t.Fatal(err)
	}
	if epochOf(t, e, wsA, u3) != baseU3+1 || epochOf(t, e, wsA, nilID) != base+3 {
		t.Errorf("member change: member %d (want %d), roles %d (want %d)", epochOf(t, e, wsA, u3), baseU3+1, epochOf(t, e, wsA, nilID), base+3)
	}
	// rollback raises nothing
	before := epochOf(t, e, wsA, nilID)
	tx, done := idTx(e, t, wsA, idOf(wsA, "u1"), true, false)
	if _, err := tx.Exec(context.Background(), chg, wsA); err != nil {
		t.Fatal(err)
	}
	done()
	if epochOf(t, e, wsA, nilID) != before {
		t.Errorf("rolled back change raised the epoch")
	}
}

// The workspace security policy, a team structure column, an elevation and a share each raise the right row.
func TestIdentityAuthzVersionRows(t *testing.T) {
	e := setup(t)
	e.idFixture(t)
	nilID := uuid.Nil
	for _, c := range []struct {
		name, sql string
		subject   uuid.UUID
		delta     int64
	}{
		{"security policy", `UPDATE workspaces SET security_policy = '{"v": 1, "x": 1}' WHERE id = $1`, nilID, 1},
		{"team structure", `UPDATE teams SET is_private = true WHERE workspace_id = $1 AND id = md5($1::text || 't2')::uuid`, nilID, 1},
		{"team name is not a structure column", `UPDATE teams SET name = 'Ops2' WHERE workspace_id = $1 AND id = md5($1::text || 't2')::uuid`, nilID, 0},
		{"elevation", `UPDATE elevations SET reason = 'again' WHERE workspace_id = $1`, idOf(wsA, "u3"), 1},
		{"share", `UPDATE issue_shares SET note = 'n' WHERE workspace_id = $1`, idOf(wsA, "u2"), 1},
	} {
		before := epochOf(t, e, wsA, c.subject)
		if err := commitAs(t, e, wsA, c.sql); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := epochOf(t, e, wsA, c.subject); got != before+c.delta {
			t.Errorf("%s: epoch %d, want %d", c.name, got, before+c.delta)
		}
	}
}
