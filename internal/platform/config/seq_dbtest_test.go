//go:build dbtest

package config_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// 03 4.4: open, save, validate, publish (lock, publishing, base compare, validation, apply, version, draft published, epochs, event), twice.
func TestPublishSequence(t *testing.T) {
	r := newRig(t, nil)
	var d config.Draft
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		if d, err = r.eng.Open(ctx, tx, subj, admin); err != nil {
			return err
		}
		if d.Status != "open" || d.BaseVersion != 0 || d.Version != 1 {
			t.Errorf("fresh draft %+v", d)
		}
		again, err := r.eng.Open(ctx, tx, subj, admin)
		if err != nil || again.ID != d.ID {
			t.Errorf("a second Open must return the one shared draft: %v %v", again.ID, err)
		}
		if d, err = r.eng.Save(ctx, tx, d.ID, json.RawMessage(`{"statuses":[1,2],"name":"A"}`), d.Version, admin); err != nil {
			return err
		}
		v, err := r.eng.Validate(ctx, tx, d.ID)
		if err != nil || !v.OK {
			t.Errorf("validate: %+v %v", v, err)
		}
		return nil
	})
	if got := r.scalar(t, wsA, `SELECT validation->>'ok' || ' ' || jsonb_array_length(validation->'warnings') FROM config_drafts`); got != "true 1" {
		t.Errorf("stored validation %q", got)
	}
	var ver config.Version
	r.must(t, func(ctx context.Context, tx db.Tx) (err error) {
		ver, err = r.eng.Publish(ctx, tx, d.ID, "first", admin)
		return err
	})
	if ver.Number != 1 || ver.Comment != "first" || r.dom.applied != 1 {
		t.Fatalf("version %+v, applied %d", ver, r.dom.applied)
	}
	sum, _ := config.Checksum(json.RawMessage(`{"statuses":[1,2],"name":"A"}`))
	got := r.scalar(t, wsA, `SELECT version || ' ' || source || ' ' || checksum || ' ' || diff::text FROM config_versions WHERE id = $1`, ver.ID)
	if want := `1 publish ` + sum + ` [{"op": "add", "path": "/name", "value": "A"}, {"op": "add", "path": "/statuses", "value": [1, 2]}]`; got != want {
		t.Errorf("version row %q, want %q", got, want)
	}
	if got := r.scalar(t, wsA, `SELECT status || ' ' || (published_version_id = $1) FROM config_drafts WHERE id = $2`, ver.ID, d.ID); got != "published true" {
		t.Errorf("draft after publish: %q", got)
	}
	if got := r.scalar(t, wsA, `SELECT workflow_epoch::text FROM config_epochs`); got != "2" {
		t.Errorf("workflow_epoch %s, want 2", got)
	}
	ev := r.outboxOf(t, wsA, "config_version.published")
	if len(ev) != 1 {
		t.Fatalf("events: %d", len(ev))
	}
	p := ev[0]["payload"].(map[string]any)["version"].(map[string]any)
	if p["number"].(float64) != 1 || p["kind"] != "workflow" || p["validation_warnings"].(float64) != 1 || p["id"] != ver.ID.String() {
		t.Errorf("payload %+v", p)
	}
	if got := r.scalar(t, wsA, `SELECT count(*)::text FROM config_drafts WHERE status IN ('open','publishing','conflicted')`); got != "0" {
		t.Errorf("open drafts after publish: %s", got)
	}
}
