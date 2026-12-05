//go:build dbtest

package roles

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// F00-U105: the statement sequence of the U21 engine (F00 8.8) and its prune, run as draqen_app under the real RLS, then the delete scope.
func TestConfigTablesEngineSequenceAndPrune(t *testing.T) {
	e := setup(t)
	su := e.conn(t, "postgres", "draqen")
	ctx := context.Background()
	u, subject := uuid.New(), uuid.New()
	for _, ws := range []uuid.UUID{wsA, wsB} {
		for _, q := range []string{insEpoch} {
			if _, err := su.Exec(ctx, q, ws); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := su.Exec(ctx, insDraft, ws, "workflow", subject, "published", u); err != nil {
			t.Fatal(err)
		}
		if _, err := su.Exec(ctx, insVersion, ws, "workflow", subject, 1, "publish"); err != nil {
			t.Fatal(err)
		}
	}
	tx, done := inRole(e, t, "draqen_app", wsA.String())
	defer done()
	step := func(name, sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	draft, ver := uuid.New(), uuid.New()
	step("create draft", `INSERT INTO config_drafts (id, workspace_id, domain, subject_id, document, base_version, created_by_id, updated_by_id) VALUES ($1, $2, 'workflow', $3, '{"a":1}', 1, $4, $4)`, draft, wsA, uuid.New(), u)
	var base int
	if err := tx.QueryRow(ctx, `SELECT base_version FROM config_drafts WHERE id = $1 FOR UPDATE`, draft).Scan(&base); err != nil || base != 1 {
		t.Fatalf("draft lock: %d %v", base, err)
	}
	step("publishing", `UPDATE config_drafts SET status = 'publishing', version = version + 1, updated_by_id = $2 WHERE id = $1`, draft, u)
	step("version insert", `INSERT INTO config_versions (id, workspace_id, domain, subject_id, version, snapshot, checksum) SELECT $1, $2, 'workflow', subject_id, 2, document, 'sum' FROM config_drafts WHERE id = $3`, ver, wsA, draft)
	step("draft published", `UPDATE config_drafts SET status = 'published', published_version_id = $2, published_at = now() WHERE id = $1`, draft, ver)
	step("epoch bump", `UPDATE config_epochs SET workflow_epoch = workflow_epoch + 1`)
	var ep int
	if err := tx.QueryRow(ctx, `SELECT workflow_epoch FROM config_epochs`).Scan(&ep); err != nil || ep != 2 {
		t.Fatalf("workflow_epoch %d %v", ep, err)
	}
	// prune: a version a draft still points at stays (FK), purging the draft first frees it; the other workspace is never touched
	if _, st := try(tx, `DELETE FROM config_versions WHERE id = $1`, ver); st != "23503" {
		t.Errorf("prune of a referenced version: state %q, want 23503", st)
	}
	if n, st := try(tx, `DELETE FROM config_drafts WHERE status IN ('published', 'discarded')`); n != 2 || st != "" {
		t.Errorf("purge of closed drafts: %d %q, want 2 rows (the other workspace keeps its own)", n, st)
	}
	step("purge", `DELETE FROM config_drafts WHERE status = 'published'`)
	if n, st := try(tx, `DELETE FROM config_versions WHERE id = $1`, ver); n != 1 || st != "" {
		t.Errorf("delete of the formerly referenced version after the purge: %d %q, want 1", n, st)
	}
	if n, st := try(tx, `DELETE FROM config_versions WHERE version < 2`); n != 1 || st != "" {
		t.Errorf("prune of old versions: %d %q, want 1", n, st)
	}
	otherWorkspaceUntouched(t, e)
	otherRolesCannotDelete(t, e)
}

func otherRolesCannotDelete(t *testing.T, e *env) {
	for _, r := range []string{"draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting"} {
		tx2, done2 := inRole(e, t, r, wsA.String())
		for _, rel := range []string{"config_drafts", "config_versions", "config_epochs"} {
			if _, st := try(tx2, `DELETE FROM `+rel); st != "42501" {
				t.Errorf("%s deletes from %s: state %q, want 42501", r, rel, st)
			}
		}
		done2()
	}
}

func otherWorkspaceUntouched(t *testing.T, e *env) {
	for _, rel := range []string{"config_drafts", "config_versions"} {
		if got := scalarOf(e, t, `SELECT count(*)::text FROM `+rel+` WHERE workspace_id = $1`, wsB); got != "1" {
			t.Errorf("%s of the other workspace: %s rows, want 1", rel, got)
		}
	}
}
