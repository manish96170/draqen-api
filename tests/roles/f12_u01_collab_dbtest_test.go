//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F12-U01 (R-F12-3, R-F12-4): collab_tickets_used is UNLOGGED, tenantless, without RLS, with no table-level privilege and no DELETE for any role but its purge function's owner, and a column grant (jti, expires_at) for draqen_app only (B61-COLLAB1); collab_chunks is UNLOGGED, has ENABLE and FORCE row level security with
// ws_isolation, a composite cascade foreign key to documents, the expiry index and no UPDATE for draqen_app.
func TestF12U01CollabTables(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	for _, tb := range []string{"collab_tickets_used", "collab_chunks"} {
		if n := column(t, e, `SELECT 'x' FROM pg_class WHERE relname = $1 AND relnamespace = 'public'::regnamespace AND relpersistence = 'u'`, tb); len(n) != 1 {
			t.Errorf("%s is not UNLOGGED", tb)
		}
		if n := column(t, e, `SELECT 'x' FROM pg_index i WHERE i.indrelid = $1::regclass AND NOT i.indisprimary AND pg_get_indexdef(i.indexrelid) LIKE '%(expires_at)'`, tb); len(n) != 1 {
			t.Errorf("%s: no index on expires_at", tb)
		}
	}
	if got := column(t, e, `SELECT string_agg(attname || ' ' || format_type(atttypid, atttypmod) || ' ' || attnotnull::text, ',' ORDER BY attnum) FROM pg_attribute WHERE attrelid = 'collab_tickets_used'::regclass AND attnum > 0 AND NOT attisdropped`); got[0] != "jti text true,expires_at timestamp with time zone true" {
		t.Errorf("collab_tickets_used columns: %s", got[0])
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'collab_tickets_used'::regclass AND contype = 'p' AND pg_get_constraintdef(oid) = 'PRIMARY KEY (jti)'`); len(n) != 1 {
		t.Errorf("collab_tickets_used has no primary key on jti")
	}
	if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = 'collab_tickets_used'::regclass`); got[0] != "falsefalse" {
		t.Errorf("collab_tickets_used row level security %s, want none (no workspace_id)", got[0])
	}
	if n := column(t, e, `SELECT 'x' FROM pg_attribute WHERE attrelid = 'collab_tickets_used'::regclass AND attname = 'workspace_id' AND NOT attisdropped`); len(n) != 0 {
		t.Errorf("collab_tickets_used has a workspace_id")
	}
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
		if n := column(t, e, `SELECT 'x' WHERE has_table_privilege($1, 'collab_tickets_used', 'UPDATE') OR has_table_privilege($1, 'collab_tickets_used', 'DELETE') OR has_table_privilege($1, 'collab_tickets_used', 'TRUNCATE')`, r); len(n) != 0 {
			t.Errorf("%s holds UPDATE, DELETE or TRUNCATE on collab_tickets_used", r)
		}
	}
	for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"} {
		if n := column(t, e, `SELECT 'x' WHERE has_table_privilege($1, 'collab_tickets_used', 'SELECT') OR has_table_privilege($1, 'collab_tickets_used', 'INSERT')`, r); len(n) != 0 {
			t.Errorf("%s holds a table-level SELECT or INSERT on collab_tickets_used", r)
		}
	}

	f12ChunkShape(t, e)
	f12ChunkBehaviour(t, e)
}

func f12ChunkShape(t *testing.T, e *env) {
	t.Helper()
	if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = 'collab_chunks'::regclass`); got[0] != "truetrue" {
		t.Errorf("collab_chunks row level security %s", got[0])
	}
	if n := column(t, e, `SELECT 'x' FROM pg_policy WHERE polrelid = 'collab_chunks'::regclass AND polname = 'ws_isolation' AND polpermissive AND polcmd = '*' AND polroles = '{0}'`); len(n) != 1 {
		t.Errorf("collab_chunks: ws_isolation is missing")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'collab_chunks'::regclass AND contype = 'p' AND pg_get_constraintdef(oid) = 'PRIMARY KEY (document_id, msg_id, idx)'`); len(n) != 1 {
		t.Errorf("collab_chunks primary key is not (document_id, msg_id, idx)")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'collab_chunks'::regclass AND conname = 'fk_collab_chunks_document_id' AND confdeltype = 'c' AND confrelid = 'documents'::regclass`); len(n) != 1 {
		t.Errorf("collab_chunks has no cascading composite foreign key to documents")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'collab_chunks'::regclass AND conname = 'fk_collab_chunks_user_id' AND confrelid = 'workspace_members'::regclass`); len(n) != 1 {
		t.Errorf("collab_chunks has no foreign key to workspace_members")
	}
	for _, p := range []struct {
		priv string
		want bool
	}{{"SELECT", true}, {"INSERT", true}, {"DELETE", true}, {"UPDATE", false}} {
		if n := column(t, e, `SELECT has_table_privilege('draqen_app', 'collab_chunks', $1)::text`, p.priv); (n[0] == "true") != p.want {
			t.Errorf("draqen_app %s on collab_chunks: %s", p.priv, n[0])
		}
	}

}

func f12ChunkBehaviour(t *testing.T, e *env) {
	t.Helper()
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	wsDoc := func(ws string) string { return `md5('` + ws + `' || 'doc')::uuid` }
	for _, ws := range []string{wsA.String(), wsB.String()} {
		if _, err := su.Exec(ctx, `INSERT INTO collab_chunks (workspace_id, document_id, msg_id, idx, total, user_id, data, expires_at) VALUES ('`+ws+`', `+wsDoc(ws)+`, 'm1', 0, 1, md5('`+ws+`' || 'u3')::uuid, '\x00', now() + interval '60 seconds')`); err != nil {
			t.Fatalf("insert chunk: %v", err)
		}
	}
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	var own, other int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM collab_chunks`).Scan(&own)
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM collab_chunks WHERE workspace_id = $1`, wsB).Scan(&other)
	_, err := tx.Exec(ctx, `INSERT INTO collab_chunks (workspace_id, document_id, msg_id, idx, total, user_id, data, expires_at) VALUES ($1::uuid, `+wsDoc(wsB.String())+`, 'm2', 0, 1, md5($1::text || 'u3')::uuid, '\x00', now())`, wsB)
	done()
	if own != 1 || other != 0 {
		t.Errorf("tenant A sees %d own and %d foreign chunks", own, other)
	}
	if sqlState(err) != "42501" {
		t.Errorf("insert of a chunk for another workspace: %v", err)
	}
	if _, err := su.Exec(ctx, strings.ReplaceAll(`DELETE FROM documents WHERE id = md5(':WS:' || 'doc')::uuid`, ":WS:", wsA.String())); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if n := column(t, e, `SELECT 'x' FROM collab_chunks WHERE workspace_id = $1`, wsA.String()); len(n) != 0 {
		t.Errorf("a purged document left %d chunks", len(n))
	}
	if n := column(t, e, `SELECT 'x' FROM collab_chunks WHERE workspace_id = $1`, wsB.String()); len(n) != 1 {
		t.Errorf("the chunk of the other workspace is gone")
	}
	// a tenant may not park a chunk of a user that is no member of the workspace
	expectRefused(t, "chunk of a non-member", func() error {
		_, err := su.Exec(ctx, `INSERT INTO collab_chunks (workspace_id, document_id, msg_id, idx, total, user_id, data, expires_at) VALUES ($1::uuid, `+wsDoc(wsB.String())+`, 'm3', 0, 1, gen_random_uuid(), '\x00', now())`, wsB)
		return err
	}(), "23503")
}

// F12-U01 (R-F12-3, B61-COLLAB1): the single-use guard works on its primary key, as draqen_app.
func TestF12U01TicketReplay(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	app := e.conn(t, "draqen_app", "draqen")
	ins := func() int64 {
		tag, err := app.Exec(ctx, `INSERT INTO collab_tickets_used (jti, expires_at) VALUES ('j1', now() + interval '30 seconds') ON CONFLICT DO NOTHING`)
		if err != nil {
			t.Fatal(err)
		}
		return tag.RowsAffected()
	}
	if a, b := ins(), ins(); a != 1 || b != 0 {
		t.Errorf("first use inserted %d rows, replay %d; want 1 and 0", a, b)
	}
}

func init() {
	roles := []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"}
	for _, tb := range []string{"collab_tickets_used", "collab_chunks"} {
		for _, r := range roles {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				allowed := tb == "collab_chunks" && r == "draqen_app" && priv != "UPDATE" || tb == "collab_tickets_used" && r == "draqen_definer" && priv == "DELETE"
				matrix = append(matrix, want{role: r, rel: tb, priv: priv, allowed: allowed})
			}
		}
	}
	for _, r := range roles {
		for _, col := range []string{"jti", "expires_at"} {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE"} {
				allowed := r == "draqen_app" && priv != "UPDATE" || r == "draqen_definer" && priv == "SELECT" && col == "expires_at"
				matrix = append(matrix, want{role: r, rel: "collab_tickets_used", col: col, priv: priv, allowed: allowed})
			}
		}
	}
}
