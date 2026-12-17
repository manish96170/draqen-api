//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"
)

// F12-U31 (R-F12-14, R-F12-15): doc_edit_requests and doc_drafts have ENABLE and FORCE row level security, ws_isolation, draqen_app SELECT, INSERT, UPDATE and DELETE and nothing for other roles.
func TestF12U31TableShape(t *testing.T) {
	e := setup(t)
	for _, tb := range []string{"doc_edit_requests", "doc_drafts"} {
		if got := column(t, e, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, tb); got[0] != "truetrue" {
			t.Errorf("%s row level security %s", tb, got[0])
		}
		if n := column(t, e, `SELECT 'x' FROM pg_policy WHERE polrelid = $1::regclass AND polname = 'ws_isolation' AND polpermissive AND polcmd = '*'`, tb); len(n) != 1 {
			t.Errorf("%s: ws_isolation is missing", tb)
		}
		for _, r := range []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"} {
			for _, p := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				got := column(t, e, `SELECT has_table_privilege($1, $2, $3)::text`, r, tb, p)[0] == "true"
				if got != (r == "draqen_app") {
					t.Errorf("%s %s on %s: %v", r, p, tb, got)
				}
			}
		}
		if n := column(t, e, `SELECT 'x' FROM pg_class c, aclexplode(c.relacl) a WHERE c.oid = $1::regclass AND (a.grantee = 0 OR a.is_grantable)`, tb); len(n) != 0 {
			t.Errorf("PUBLIC or a grant option on %s", tb)
		}
	}
	if n := column(t, e, `SELECT 'x' FROM pg_class WHERE oid = 'doc_drafts'::regclass AND reloptions @> ARRAY['fillfactor=70']`); len(n) != 1 {
		t.Errorf("doc_drafts has no fillfactor 70")
	}
	if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conrelid = 'doc_drafts'::regclass AND contype = 'p' AND pg_get_constraintdef(oid) = 'PRIMARY KEY (document_id, user_id)'`); len(n) != 1 {
		t.Errorf("doc_drafts primary key is not (document_id, user_id)")
	}
	for _, c := range []string{"fk_doc_edit_requests_document_id", "fk_doc_drafts_document_id"} {
		if n := column(t, e, `SELECT 'x' FROM pg_constraint WHERE conname = $1 AND confdeltype = 'c' AND confrelid = 'documents'::regclass AND array_length(conkey, 1) = 2`, c); len(n) != 1 {
			t.Errorf("%s is not a cascading composite foreign key to documents", c)
		}
	}
	for _, ix := range []string{"ix_doc_edit_requests_fifo", "ix_doc_edit_requests_expiry", "ux_doc_edit_requests_pending"} {
		if n := column(t, e, `SELECT 'x' FROM pg_indexes WHERE indexname = $1 AND indexdef LIKE '%WHERE (state = ''pending''::text)'`, ix); len(n) != 1 {
			t.Errorf("%s is not a partial index on pending rows", ix)
		}
	}
}

func f12Req(ws, who, state string) string {
	return `INSERT INTO doc_edit_requests (workspace_id, document_id, requester_id, state, expires_at) VALUES ('` + ws + `', md5('` + ws + `' || 'doc')::uuid, md5('` + ws + `' || '` + who + `')::uuid, '` + state + `', now() + interval '60 seconds')`
}

// F12-U31 (R-F12-14): one pending request per requester and document, the state and message checks, member foreign keys, tenant isolation, cascade on document delete.
func TestF12U31EditRequests(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	a, b := wsA.String(), wsB.String()
	for _, q := range []string{f12Req(a, "u3", "pending"), f12Req(b, "u3", "pending"), f12Req(a, "u3", "denied"), f12Req(a, "u3", "cancelled")} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	_, err := su.Exec(ctx, f12Req(a, "u3", "pending"))
	expectRefused(t, "second pending request", err, "23505")
	_, err = su.Exec(ctx, f12Req(a, "u3", "bogus"))
	expectRefused(t, "bad state", err, "23514")
	_, err = su.Exec(ctx, `INSERT INTO doc_edit_requests (workspace_id, document_id, requester_id, message, expires_at) VALUES ('`+a+`', md5('`+a+`' || 'doc')::uuid, md5('`+a+`' || 'u3')::uuid, '`+strings.Repeat("x", 141)+`', now())`)
	expectRefused(t, "message over 140", err, "23514")
	_, err = su.Exec(ctx, `INSERT INTO doc_edit_requests (workspace_id, document_id, requester_id, expires_at) VALUES ('`+a+`', md5('`+a+`' || 'doc')::uuid, gen_random_uuid(), now())`)
	expectRefused(t, "requester that is no member", err, "23503")
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	var own, other int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM doc_edit_requests WHERE state = 'pending'`).Scan(&own)
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM doc_edit_requests WHERE workspace_id = $1`, wsB).Scan(&other)
	_, err = tx.Exec(ctx, f12Req(b, "u3", "denied"))
	done()
	if own != 1 || other != 0 {
		t.Errorf("tenant A sees %d own pending and %d foreign requests", own, other)
	}
	expectRefused(t, "insert for another workspace", err, "42501")
	if _, err := su.Exec(ctx, `DELETE FROM documents WHERE id = md5('`+a+`' || 'doc')::uuid`); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if n := column(t, e, `SELECT 'x' FROM doc_edit_requests WHERE workspace_id = $1`, a); len(n) != 0 {
		t.Errorf("a purged document left %d requests", len(n))
	}
	if n := column(t, e, `SELECT 'x' FROM doc_edit_requests WHERE workspace_id = $1`, b); len(n) != 1 {
		t.Errorf("the request of the other workspace is gone")
	}
}

func init() {
	roles := []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance", "draqen_definer"}
	for _, tb := range []string{"doc_edit_requests", "doc_drafts"} {
		for _, r := range roles {
			for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
				matrix = append(matrix, want{role: r, rel: tb, priv: priv, allowed: r == "draqen_app"})
			}
		}
	}
}
