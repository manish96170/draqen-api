//go:build dbtest

package publish_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

var all = []string{"workflow.edit", "workflow.transitions.edit", "gate.manage", "workflow.publish", "config.version.restore", "config.version.read"}

func (r *rig) restore(ws, wf uuid.UUID, n int) (d config.Draft, err error) {
	err = r.tx(ws, func(ctx context.Context, tx db.Tx) error {
		d, err = r.svc.Restore(ctx, tx, publish.RestoreInput{WorkflowID: wf, Number: n, By: admin, Actor: reqctx.Actor{WorkspaceID: ws, UserID: admin}})
		return err
	})
	return d, err
}

// RULE-58: restore opens a draft from an old snapshot, touches no workflow row, and publishing it writes version n+1 with source restore.
func TestRestoreThenPublish(t *testing.T) {
	r := newDBRig(t, true, all...)
	d1 := r.patch(t, upd(2, `,"color":"#111111"`))
	if _, err := r.publish(wsA, wfA, d1.Version); err != nil {
		t.Fatal(err)
	}
	d2 := r.patch(t, upd(2, `,"color":"#222222"`))
	if _, err := r.publish(wsA, wfA, d2.Version); err != nil {
		t.Fatal(err)
	}
	d, err := r.restore(wsA, wfA, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.scalar(t, wsA, `SELECT color FROM statuses WHERE id = $1`, id(2)); got != "#222222" {
		t.Fatalf("restore must not touch rows: %s", got)
	}
	var doc draft.Doc
	if err := json.Unmarshal(d.Document, &doc); err != nil || doc.Statuses[1].Color != "#111111" {
		t.Fatalf("snapshot %v %v", doc.Statuses, err)
	}
	res, err := r.publish(wsA, wfA, d.Version)
	if err != nil || res.Number != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := r.scalar(t, wsA, `SELECT source || ' ' || restored_from_version FROM config_versions WHERE subject_id = $1 AND version = 3`, wfA); got != "restore 1" {
		t.Fatalf("version row %s", got)
	}
	if got := r.scalar(t, wsA, `SELECT color FROM statuses WHERE id = $1`, id(2)); got != "#111111" {
		t.Fatalf("restored publish must apply: %s", got)
	}
}

// RULE-58: a soft-deleted status returns unless a plan that is still to run names it; the refused restore leaves no draft.
func TestRestoreDeletedStatus(t *testing.T) {
	r := newDBRig(t, true, all...)
	d := r.patch(t, upd(2, `,"color":"#111111"`))
	if _, err := r.publish(wsA, wfA, d.Version); err != nil {
		t.Fatal(err)
	}
	snap := `{"v":1,"workflow":{"name_i18n":{"en":"A"}},"statuses":[` + statusJSON(1, "backlog", true, "a") + `,` + statusJSON(2, "started", false, "b") + `,` + statusJSON(3, "completed", false, "c") + `,` +
		statusJSON(4, "canceled", false, "d") + `,` + statusJSON(9, "started", false, "z") + `],"sla_pause_status_ids":[],"transitions":[],"deletions":[]}`
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+wsA.String()+`', false);
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, deleted_at) VALUES ('`+id(9).String()+`', '`+wsA.String()+`', '`+wfA.String()+`', '{"en":"Old"}', 'Old', 'started', 'z', now());
INSERT INTO config_versions (id, workspace_id, domain, subject_id, version, snapshot, checksum) VALUES ('`+id(90).String()+`', '`+wsA.String()+`', 'workflow', '`+wfA.String()+`', 2, '`+snap+`'::jsonb, 'x');
INSERT INTO status_deletion_plans (id, workspace_id, workflow_id, status_id, replacements, status, requested_by_id) VALUES ('`+id(91).String()+`', '`+wsA.String()+`', '`+wfA.String()+`', '`+id(9).String()+`', '{}', 'planned', '`+admin.String()+`')`)
	_, err := r.restore(wsA, wfA, 2)
	var ae *apperr.Error
	if !errors.As(err, &ae) || len(ae.Fields) != 1 || ae.Fields[0].Code != publish.CodeRestoreDeleted {
		t.Fatalf("a status named by a plan must not return: %v", err)
	}
	if got := r.scalar(t, wsA, `SELECT count(*) FROM config_drafts WHERE domain = 'workflow' AND subject_id = $1 AND status = 'open'`, wfA); got != "0" {
		t.Fatalf("a refused restore leaves no draft: %s", got)
	}
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+wsA.String()+`', false); UPDATE status_deletion_plans SET status = 'cancelled' WHERE id = '`+id(91).String()+`'`)
	d, err = r.restore(wsA, wfA, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.publish(wsA, wfA, d.Version); err != nil {
		t.Fatal(err)
	}
	if got := r.scalar(t, wsA, `SELECT coalesce(deleted_at::text, 'live') FROM statuses WHERE id = $1`, id(9)); got != "live" {
		t.Fatalf("status not revived: %s", got)
	}
}

func statusJSON(n int, cat string, def bool, key string) string {
	d := "false"
	if def {
		d = "true"
	}
	return `{"id":"` + id(n).String() + `","name_i18n":{"en":"S` + string(rune('0'+n)) + `"},"category":"` + cat + `","color":"#8A8F98","is_default":` + d + `,"sort_key":"` + key + `"}`
}
