//go:build dbtest

package publish_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func (r *rig) outbox(t *testing.T, ws uuid.UUID, typ string) (out []map[string]any) {
	t.Helper()
	r.tdb.OwnerExec(t, `GRANT SELECT ON outbox TO draqen_app`)
	err := r.h.Read(r.ctx(ws), func(ctx context.Context, q db.Querier) error {
		rows, err := q.Query(ctx, `SELECT envelope FROM outbox WHERE workspace_id = $1 AND type = $2 ORDER BY seq, created_at`, ws, typ)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var m map[string]any
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			out = append(out, m)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (r *rig) count(t *testing.T, ws uuid.UUID, sql string, args ...any) string {
	return r.scalar(t, ws, sql, args...)
}

// Acceptance: single-tx publish with events origin=publish (RULE-56).
func TestPublishAppliesInOneTransaction(t *testing.T) {
	r := newDBRig(t, true, "workflow.edit", "workflow.transitions.edit", "gate.manage", "workflow.publish")
	d := r.patch(t,
		op(draft.OpUpdateMeta, `{"name_i18n":{"en":"Renamed"}}`),
		upd(2, `,"color":"#0A0B0C","category":"unstarted"`),
		op(draft.OpStatusAdd, `{"id":"`+id(5).String()+`","name_i18n":{"en":"Review"},"category":"started"}`),
		op(draft.OpTransUpsert, `{"id":"`+id(13).String()+`","from_status_id":"`+id(3).String()+`","to_status_id":"`+id(4).String()+`"}`),
		op(draft.OpACLSet, `{"transition_id":"`+id(13).String()+`","access_mode":"restricted","entries":[{"subject_type":"role","role_id":"`+roleA.String()+`","effect":"allow"}]}`),
		op(draft.OpGateUpsert, `{"id":"`+id(40).String()+`","transition_id":"`+id(11).String()+`","gate_type":"comment_required","config":{"visibility":"any","min_length":3,"must_be_new_in_this_change":true}}`),
	)
	epoch := r.count(t, wsA, `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`, wsA)
	res, err := r.publish(wsA, wfA, d.Version)
	if err != nil || res.Outcome != "" || res.Number != 1 {
		t.Fatalf("publish: %+v %v", res, err)
	}
	if got := r.count(t, wsA, `SELECT name_default || ':' || published_version FROM workflows WHERE id = $1`, wfA); got != "Renamed:1" {
		t.Fatalf("workflow row %s", got)
	}
	if got := r.count(t, wsA, `SELECT color || category || version FROM statuses WHERE id = $1`, id(2)); got != "#0A0B0Cunstarted2" {
		t.Fatalf("status row %s", got)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM statuses WHERE workflow_id = $1 AND deleted_at IS NULL`, wfA); got != "5" {
		t.Fatalf("statuses %s", got)
	}
	if got := r.count(t, wsA, `SELECT access_mode FROM workflow_transitions WHERE id = $1`, id(13)); got != "restricted" {
		t.Fatalf("transition %s", got)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM workflow_transition_acl WHERE transition_id = $1 AND role_id = $2`, id(13), roleA); got != "1" {
		t.Fatalf("acl %s", got)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM workflow_gates WHERE id = $1`, id(40)); got != "1" {
		t.Fatalf("gate %s", got)
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM config_references WHERE referrer_type = 'workflow_gate' AND referrer_id = $1`, id(40)); got != "2" {
		t.Fatalf("gate references %s", got)
	}
	if got := r.count(t, wsA, `SELECT workflow_epoch FROM config_epochs WHERE workspace_id = $1`, wsA); got != next(epoch) {
		t.Fatalf("epoch %s, was %s", got, epoch)
	}
	if got := r.count(t, wsA, `SELECT status FROM config_drafts WHERE id = $1`, d.ID); got != "published" {
		t.Fatalf("draft %s", got)
	}
	for _, typ := range []string{"workflow.updated", "status.created", "status.updated", "status.reordered", "transition.updated", "gate.created"} {
		evs := r.outbox(t, wsA, typ)
		if len(evs) == 0 {
			t.Fatalf("no %s event", typ)
		}
		if o := evs[0]["origin"].(map[string]any); o["type"] != "publish" {
			t.Fatalf("%s origin %v", typ, o)
		}
	}
	if len(r.outbox(t, wsA, "config_version.published")) != 1 {
		t.Fatal("the engine's version event is missing")
	}
	if got := r.count(t, wsA, `SELECT count(*) FROM jobs WHERE kind = 'issues.recompute_status_category'`); got != "1" {
		t.Fatalf("recompute jobs %s", got)
	}
}

func next(s string) string {
	n, _ := strconv.Atoi(s)
	return strconv.Itoa(n + 1)
}
