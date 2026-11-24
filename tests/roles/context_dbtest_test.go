//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestSetContext(t *testing.T) {
	e := setup(t)
	c := e.conn(t, "draqen_app", "draqen")
	ctx := context.Background()
	tx, _ := c.Begin(ctx)
	var re, ae int64
	var ws, user, mt, at string
	if err := tx.QueryRow(ctx, `SELECT roles_epoch, authz_epoch FROM app.set_context($1, $2, 'internal', 'user')`, wsA, wsB).Scan(&re, &ae); err != nil || re != 1 || ae != 1 {
		t.Fatalf("epochs %d %d: %v", re, ae, err)
	}
	if err := tx.QueryRow(ctx, `SELECT current_setting('app.workspace_id'), current_setting('app.user_id'), current_setting('app.member_type'), current_setting('app.actor_type')`).Scan(&ws, &user, &mt, &at); err != nil ||
		ws != wsA.String() || user != wsB.String() || mt != "internal" || at != "user" {
		t.Fatalf("GUCs %q %q %q %q: %v", ws, user, mt, at, err)
	}
	_ = tx.Commit(ctx)
	if err := c.QueryRow(ctx, `SELECT current_setting('app.workspace_id', true)`).Scan(&ws); err != nil || ws != "" {
		t.Fatalf("the context outlived its transaction: %q %v", ws, err)
	}
	for name, q := range map[string]string{
		"member type": `SELECT app.set_context($1, NULL, 'root', 'user')`, "actor type": `SELECT app.set_context($1, NULL, 'internal', 'god')`,
		"null member type": `SELECT app.set_context($1, NULL, NULL, 'user')`, "nil workspace": `SELECT app.set_context('00000000-0000-0000-0000-000000000000'::uuid, NULL, 'internal', 'user') WHERE $1::uuid IS NOT NULL`,
	} {
		_, err := c.Exec(ctx, q, wsA)
		if sqlState(err) != "22023" {
			t.Errorf("%s: got %v, want 22023", name, err)
		}
	}
	if _, err := c.Exec(ctx, `SELECT app.set_context('not-a-uuid', NULL, 'internal', 'user')`); sqlState(err) != "22P02" {
		t.Errorf("bad uuid: %v", err)
	}
	for _, u := range []string{"draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		if _, err := e.conn(t, u, "draqen").Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, wsA); sqlState(err) != "42501" {
			t.Errorf("%s must not execute set_context: %v", u, err)
		}
	}
}

func TestNextSyncIDForAppAndWorkerOnly(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, u := range []string{"draqen_app", "draqen_worker"} {
		tx, _ := e.conn(t, u, "draqen").Begin(ctx)
		var a, b int64
		if _, err := tx.Exec(ctx, `SELECT app.set_context($1, NULL, 'internal', 'user')`, uuid.New()); err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `SELECT ops.next_sync_id(), ops.next_sync_id(3)`).Scan(&a, &b); err != nil || a != 1 || b != 4 {
			t.Fatalf("%s: %d %d %v", u, a, b, err)
		}
		if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE workspace_sync SET last_sync_id = 0`); sqlState(err) != "42501" {
			t.Errorf("%s updated workspace_sync directly: %v", u, err)
		}
		_ = tx.Rollback(ctx)
	}
	for _, u := range []string{"draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		if _, err := e.conn(t, u, "draqen").Exec(ctx, `SELECT ops.next_sync_id()`); sqlState(err) != "42501" {
			t.Errorf("%s executes ops.next_sync_id: %v", u, err)
		}
	}
	c := e.conn(t, "draqen_app", "draqen")
	if _, err := c.Exec(ctx, `SELECT audit.write('x.y', 'log', 'success', NULL, NULL, '{}')`); err == nil {
		t.Error("audit.write without a workspace must refuse")
	}
}
