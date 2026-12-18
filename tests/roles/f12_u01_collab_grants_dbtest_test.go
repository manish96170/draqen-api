//go:build dbtest

package roles

import (
	"context"
	"testing"
)

// B61-COLLAB1: draqen_app claims a ticket with INSERT ... ON CONFLICT DO NOTHING RETURNING, reads it back, and can do nothing else on the table.
func TestF12U01TicketAppGrant(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	app := e.conn(t, "draqen_app", "draqen")
	claim := func() int {
		rows, err := app.Query(ctx, `INSERT INTO collab_tickets_used (jti, expires_at) VALUES ('k1', now() + interval '30 seconds') ON CONFLICT DO NOTHING RETURNING jti`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			n++
		}
		return n
	}
	if a, b := claim(), claim(); a != 1 || b != 0 {
		t.Errorf("claim returned %d rows, replay %d; want 1 and 0", a, b)
	}
	var n int
	if err := app.QueryRow(ctx, `SELECT count(*) FROM collab_tickets_used WHERE jti = 'k1' AND expires_at > now()`).Scan(&n); err != nil || n != 1 {
		t.Errorf("draqen_app select: %d, %v", n, err)
	}
	_, err := app.Exec(ctx, `DELETE FROM collab_tickets_used WHERE jti = 'k1'`)
	expectRefused(t, "app delete", err, "42501")
	_, err = app.Exec(ctx, `UPDATE collab_tickets_used SET expires_at = now() WHERE jti = 'k1'`)
	expectRefused(t, "app update", err, "42501")
	_, err = app.Exec(ctx, `TRUNCATE collab_tickets_used`)
	expectRefused(t, "app truncate", err, "42501")
	_, err = app.Exec(ctx, `SELECT doc.purge_expired_collab_tickets()`)
	expectRefused(t, "app purge", err, "42501")
}

// B61-COLLAB1: the grant is by column; no table-level privilege exists for anybody, and the two columns are all the table has.
func TestF12U01TicketColumnGrantsOnly(t *testing.T) {
	e := setup(t)
	if got := column(t, e, `SELECT string_agg(column_name || ':' || privilege_type, ',' ORDER BY column_name, privilege_type) FROM information_schema.column_privileges
	  WHERE table_name = 'collab_tickets_used' AND table_schema = 'public' AND grantee = 'draqen_app'`); got[0] != "expires_at:INSERT,expires_at:SELECT,jti:INSERT,jti:SELECT" {
		t.Errorf("draqen_app column privileges: %s", got[0])
	}
	if n := column(t, e, `SELECT grantee || ':' || privilege_type FROM information_schema.table_privileges WHERE table_name = 'collab_tickets_used' AND table_schema = 'public'
	  AND grantee NOT IN ('draqen_migrate', 'postgres', 'draqen_definer')`); len(n) != 0 {
		t.Errorf("table-level privileges on collab_tickets_used: %v", n)
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class c, aclexplode(c.relacl) a WHERE c.oid = 'collab_tickets_used'::regclass AND (a.grantee = 0 OR a.is_grantable)`); len(n) != 0 {
		t.Errorf("PUBLIC or a grant option on collab_tickets_used")
	}
	if got := column(t, e, `SELECT count(*)::text FROM pg_attribute WHERE attrelid = 'collab_tickets_used'::regclass AND attnum > 0 AND NOT attisdropped`); got[0] != "2" {
		t.Errorf("collab_tickets_used has %s columns, want 2", got[0])
	}
}

// B61-COLLAB2: the purge deletes expired rows only and returns their count; draqen_system alone may call it.
func TestF12U01PurgeExpiredTickets(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(ctx, `INSERT INTO collab_tickets_used (jti, expires_at) VALUES ('old1', now() - interval '1 second'), ('old2', now() - interval '1 hour'), ('live1', now() + interval '30 seconds')`); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := e.conn(t, "draqen_system", "draqen").QueryRow(ctx, `SELECT doc.purge_expired_collab_tickets()`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("purge returned %d, %v; want 2", n, err)
	}
	if got := column(t, e, `SELECT string_agg(jti, ',' ORDER BY jti) FROM collab_tickets_used`); got[0] != "live1" {
		t.Errorf("rows left after the purge: %s", got[0])
	}
	if err := e.conn(t, "draqen_system", "draqen").QueryRow(ctx, `SELECT doc.purge_expired_collab_tickets()`).Scan(&n); err != nil || n != 0 {
		t.Errorf("second purge returned %d, %v; want 0", n, err)
	}
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
		_, err := e.conn(t, r, "draqen").Exec(ctx, `SELECT doc.purge_expired_collab_tickets()`)
		expectRefused(t, r+" purge", err, "42501")
	}
	if n := column(t, e, `SELECT 'x' FROM collab_tickets_used WHERE jti = 'live1'`); len(n) != 1 {
		t.Errorf("the live ticket is gone")
	}
}

// B61-COLLAB2: SECURITY DEFINER, owner draqen_definer, pinned search path, bigint result, EXECUTE for draqen_system only (and the owner), none for PUBLIC.
func TestF12U01PurgeFunctionShape(t *testing.T) {
	e := setup(t)
	if n := column(t, e, `SELECT 'x' FROM pg_proc p WHERE p.oid = 'doc.purge_expired_collab_tickets()'::regprocedure AND p.prosecdef AND pg_get_userbyid(p.proowner) = 'draqen_definer'
	  AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp'] AND p.prorettype = 'bigint'::regtype AND NOT p.proretset AND p.pronargs = 0`); len(n) != 1 {
		t.Errorf("owner, definer flag, search path or result type of the purge function")
	}
	if got := column(t, e, `SELECT string_agg(DISTINCT a.grantee::regrole::text, ',' ORDER BY a.grantee::regrole::text) FROM pg_proc p, aclexplode(p.proacl) a WHERE p.oid = 'doc.purge_expired_collab_tickets()'::regprocedure`); got[0] != "draqen_definer,draqen_system" {
		t.Errorf("EXECUTE holders: %s", got[0])
	}
	if n := column(t, e, `SELECT 'x' FROM pg_proc p, aclexplode(p.proacl) a WHERE p.oid = 'doc.purge_expired_collab_tickets()'::regprocedure AND a.grantee = 0`); len(n) != 0 {
		t.Errorf("PUBLIC holds EXECUTE")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_namespace n, aclexplode(n.nspacl) a WHERE n.nspname = 'doc' AND a.grantee = 0`); len(n) != 0 {
		t.Errorf("PUBLIC holds a privilege on schema doc")
	}
}
