//go:build dbtest

package roles

import (
	"context"
	"testing"
)

func f12Draft(ws, who, cols, vals string) string {
	return `INSERT INTO doc_drafts (workspace_id, document_id, user_id, base_content_version, content_hash, content_bytes, compressed_bytes, expires_at` + cols + `) VALUES ('` + ws + `', md5('` + ws + `' || 'doc')::uuid, md5('` + ws + `' || '` + who + `')::uuid, 0, '\x00', 1, 1, now() + interval '30 days'` + vals + `)`
}

// F12-U31 (R-F12-15): one draft per (document, user), the encoding checks, member foreign key, tenant isolation, cascade on document delete.
func TestF12U31Drafts(t *testing.T) {
	e := setup(t)
	e.planFixture(t)
	ctx := context.Background()
	su := e.conn(t, "postgres", "draqen")
	a, b := wsA.String(), wsB.String()
	for _, q := range []string{f12Draft(a, "u3", ", content_json", ", '{}'"), f12Draft(b, "u3", ", content_json", ", '{}'"), f12Draft(a, "u2", ", encoding, content_z", ", 'zstd', '\\x01'")} {
		if _, err := su.Exec(ctx, q); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	_, err := su.Exec(ctx, f12Draft(a, "u3", ", content_json", ", '{}'"))
	expectRefused(t, "second draft of a user", err, "23505")
	_, err = su.Exec(ctx, f12Draft(a, "u5", ", encoding", ", 'rar'"))
	expectRefused(t, "bad encoding", err, "23514")
	_, err = su.Exec(ctx, f12Draft(a, "u5", "", ""))
	expectRefused(t, "json draft without content_json", err, "23514")
	_, err = su.Exec(ctx, f12Draft(a, "u5", ", content_json, content_z", ", '{}', '\\x01'"))
	expectRefused(t, "json draft with content_z", err, "23514")
	_, err = su.Exec(ctx, f12Draft(a, "u5", ", encoding, content_json", ", 'gzip', '{}'"))
	expectRefused(t, "gzip draft with content_json", err, "23514")
	_, err = su.Exec(ctx, `INSERT INTO doc_drafts (workspace_id, document_id, user_id, base_content_version, content_hash, content_bytes, compressed_bytes, expires_at, content_json) VALUES ('`+a+`', md5('`+a+`' || 'doc')::uuid, gen_random_uuid(), 0, '\x00', 1, 1, now(), '{}')`)
	expectRefused(t, "draft of a non-member", err, "23503")
	tx, done := issTx(e, t, wsA, idOf(wsA, "u3"), "internal")
	var own, other int
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM doc_drafts`).Scan(&own)
	_ = tx.QueryRow(ctx, `SELECT count(*) FROM doc_drafts WHERE workspace_id = $1`, wsB).Scan(&other)
	_, err = tx.Exec(ctx, f12Draft(b, "u2", ", content_json", ", '{}'"))
	done()
	if own != 2 || other != 0 {
		t.Errorf("tenant A sees %d own and %d foreign drafts", own, other)
	}
	expectRefused(t, "insert for another workspace", err, "42501")
	if _, err := su.Exec(ctx, `DELETE FROM documents WHERE id = md5('`+a+`' || 'doc')::uuid`); err != nil {
		t.Fatalf("delete document: %v", err)
	}
	if n := column(t, e, `SELECT 'x' FROM doc_drafts WHERE workspace_id = $1`, a); len(n) != 0 {
		t.Errorf("a purged document left %d drafts", len(n))
	}
	if n := column(t, e, `SELECT 'x' FROM doc_drafts WHERE workspace_id = $1`, b); len(n) != 1 {
		t.Errorf("the draft of the other workspace is gone")
	}
}
