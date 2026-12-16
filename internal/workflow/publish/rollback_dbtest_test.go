//go:build dbtest

package publish_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// Acceptance: SLA write-through rolled back on failure. A failing hook leaves workflow rows, version, epoch, events and jobs as they were and the
// draft open; a retry after the hook recovers publishes once.
func TestSLAFailureRollsEverythingBack(t *testing.T) {
	r := newDBRig(t, true, "workflow.edit", "workflow.transitions.edit", "gate.manage", "sla.policy.manage", "workflow.publish")
	d := r.patch(t, upd(2, `,"color":"#0A0B0C","category":"unstarted"`), op(draft.OpStatusSLAPause, `{"id":"`+id(2).String()+`","enabled":true}`))
	epoch := r.count(t, wsA, `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`, wsA)
	r.sla.fail = context.DeadlineExceeded
	if _, err := r.publish(wsA, wfA, d.Version); err == nil {
		t.Fatal("a failing SLA hook must fail the publish")
	}
	if len(r.sla.calls) != 1 {
		t.Fatalf("the hook ran %d times", len(r.sla.calls))
	}
	if got := r.count(t, wsA, `SELECT color || category FROM statuses WHERE id = $1`, id(2)); got != "#8A8F98started" {
		t.Fatalf("status row changed: %s", got)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM config_versions WHERE subject_id = $1`, wfA); got != "0" {
		t.Fatalf("versions %s", got)
	}
	if got := r.count(t, wsA, `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`, wsA); got != epoch {
		t.Fatalf("epoch moved %s -> %s", epoch, got)
	}
	if got := r.count(t, wsA, `SELECT status FROM config_drafts WHERE id = $1`, d.ID); got != "open" {
		t.Fatalf("draft %s", got)
	}
	for _, typ := range []string{"status.updated", "config_version.published", "workflow.updated"} {
		if n := len(r.outbox(t, wsA, typ)); n != 0 {
			t.Fatalf("%d %s events survived the rollback", n, typ)
		}
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM jobs WHERE kind = 'issues.recompute_status_category'`); got != "0" {
		t.Fatalf("recompute jobs %s", got)
	}
	r.sla.fail = nil
	if res, err := r.publish(wsA, wfA, d.Version); err != nil || res.Number != 1 {
		t.Fatalf("retry: %+v %v", res, err)
	}
	if got := r.count(t, wsA, `SELECT color FROM statuses WHERE id = $1`, id(2)); got != "#0A0B0C" {
		t.Fatalf("retry did not apply: %s", got)
	}
}

// Replay (idempotency): the same call repeated returns the same version and applies nothing again.
func TestPublishReplay(t *testing.T) {
	r := newDBRig(t, true, "workflow.edit", "workflow.publish")
	d := r.patch(t, upd(2, `,"color":"#0A0B0C"`))
	first, err := r.publish(wsA, wfA, d.Version)
	if err != nil {
		t.Fatal(err)
	}
	again, err := r.publish(wsA, wfA, d.Version)
	if err != nil || !again.Replayed || again.Number != first.Number || again.VersionID != first.VersionID {
		t.Fatalf("replay %+v vs %+v: %v", again, first, err)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM config_versions WHERE subject_id = $1`, wfA); got != "1" {
		t.Fatalf("versions %s", got)
	}
	if n := len(r.outbox(t, wsA, "status.updated")); n != 1 {
		t.Fatalf("status.updated emitted %d times", n)
	}
	if _, err := r.publish(wsA, wfA, d.Version+7); err == nil {
		t.Fatal("a wrong expected_draft_version is a conflict")
	}
}

// Validation facts come from rows: a strict team makes an unreachable status an error; references and roles are read from the database.
func TestValidationFactsFromRows(t *testing.T) {
	r := newDBRig(t, true, "workflow.edit", "workflow.transitions.edit", "workflow.publish")
	r.patch(t, upd(2, `,"color":"#0A0B0C"`))
	r.tdb.OwnerExec(t, `SELECT set_config('app.workspace_id', '`+wsA.String()+`', false);
INSERT INTO config_references (id, workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path) VALUES ('`+id(80).String()+`', '`+wsA.String()+`', 'rule', '`+id(81).String()+`', 'status', '`+id(4).String()+`', '/x')`)
	err := r.h.Read(r.ctx(wsA), func(ctx context.Context, q db.Querier) error {
		n, err := publish.PgStore{}.References(ctx, q, wsA, []uuid.UUID{id(4), id(3)})
		if err != nil || n[id(4)] != 1 || n[id(3)] != 0 {
			t.Errorf("references %v %v", n, err)
		}
		c, err := publish.PgStore{}.IssueCounts(ctx, q, wsA, []uuid.UUID{id(4)})
		if err != nil || c[id(4)] != 0 {
			t.Errorf("issue counts %v %v", c, err)
		}
		ok, err := publish.PgStore{}.RolesExist(ctx, q, wsA, []uuid.UUID{roleA, id(99)})
		if err != nil || !ok[roleA] || ok[id(99)] {
			t.Errorf("roles %v %v", ok, err)
		}
		g, err := publish.PgStore{}.GroupsExist(ctx, q, wsA, []uuid.UUID{id(98)})
		if err != nil || g[id(98)] {
			t.Errorf("groups %v %v", g, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
