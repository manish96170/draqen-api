//go:build dbtest

package fieldcfg_test

import (
	"context"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestTenantIsolation(t *testing.T) {
	r := newMxRig(t, true)
	res, _ := r.put(t, wsCell(map[string]any{"is_visible": true}))
	if _, err := r.publish(t, res.Draft.Version); err != nil {
		t.Fatal(err)
	}
	var rows []fieldcfg.LiveRow
	if err := r.tx(lid("wb"), func(ctx context.Context, tx db.Tx) (e error) {
		rows, e = fieldcfg.PgStore{}.Rows(ctx, tx, lid("wb"))
		return e
	}); err != nil || len(rows) != 0 {
		t.Fatalf("workspace B sees %d rows (%v)", len(rows), err)
	}
	// a team of workspace A cannot be used as a scope from workspace B
	err := r.tx(lid("wb"), func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.GetMatrix(ctx, tx, r.act(lid("wb")), fieldcfg.ScopeRef{Scope: "team", Team: ptr(lid("ta"))}, "", "")
		return e
	})
	if err == nil {
		t.Fatal("foreign team accepted as scope")
	}
	err = r.tx(lid("wb"), func(ctx context.Context, tx db.Tx) error {
		_, e := r.svc.PutCells(ctx, tx, r.act(lid("wb")), fieldcfg.CellsInput{Scope: fieldcfg.ScopeRef{Scope: "team", Team: ptr(lid("ta"))}, Cells: []fieldcfg.CellPatch{{Field: "builtin:priority", Set: map[string]any{"is_visible": false}}}})
		return e
	})
	if err == nil {
		t.Fatal("a write named a foreign team")
	}
}

func TestStaleExpectedVersionAndSecondDraftEditor(t *testing.T) {
	r := newMxRig(t, true)
	res, _ := r.put(t, wsCell(map[string]any{"is_visible": true}))
	in := wsCell(map[string]any{"is_visible": false})
	in.ExpectedDraftVersion = res.Draft.Version - 1 + 0
	if res.Draft.Version > 1 {
		in.ExpectedDraftVersion = res.Draft.Version - 1
	} else {
		in.ExpectedDraftVersion = 99
	}
	if _, err := r.put(t, in); err == nil {
		t.Fatal("a stale expected_draft_version was accepted")
	}
	if _, err := r.publish(t, 99); err == nil {
		t.Fatal("publish with a stale version")
	}
}

func TestBelowPlusPublishesInOneRequest(t *testing.T) {
	r := newMxRig(t, false)
	res, err := r.put(t, wsCell(map[string]any{"is_visible": true}))
	if err != nil || !res.Published || res.Draft != nil {
		t.Fatalf("%v %+v", err, res)
	}
	if r.count(t, `SELECT count(*) FROM field_configs`) != 1 || r.count(t, `SELECT count(*) FROM config_drafts WHERE domain = 'fields' AND status IN ('open','conflicted')`) != 0 {
		t.Fatal("direct publish kept a draft or wrote no row")
	}
	// a validation failure changes nothing
	_, err = r.put(t, fieldcfg.CellsInput{Scope: fieldcfg.ScopeRef{Scope: "workspace"}, Cells: []fieldcfg.CellPatch{{Field: "builtin:title", Set: map[string]any{"required_mode": "never"}}}})
	if err == nil || r.count(t, `SELECT count(*) FROM field_configs`) != 1 {
		t.Fatalf("%v", err)
	}
}

func TestRestoreOpensDraftFromSnapshotAndPublishesNothing(t *testing.T) {
	r := newMxRig(t, true)
	res, _ := r.put(t, wsCell(map[string]any{"is_visible": true}))
	if _, err := r.publish(t, res.Draft.Version); err != nil {
		t.Fatal(err)
	}
	res, _ = r.put(t, wsCell(map[string]any{"is_visible": false}))
	if _, err := r.publish(t, res.Draft.Version); err != nil {
		t.Fatal(err)
	}
	var d fieldcfg.DraftResult
	err := r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) (e error) {
		d, e = r.svc.Restore(ctx, tx, r.act(lid("wa")), 1)
		return e
	})
	if err != nil || d.Draft == nil || d.Published || d.Draft.ChangedCells != 1 {
		t.Fatalf("%v %+v", err, d)
	}
	if n := r.count(t, `SELECT count(*) FROM field_configs WHERE is_visible = false`); n != 1 {
		t.Fatal("restore changed live rows")
	}
	if n := r.count(t, `SELECT count(*) FROM issues WHERE custom = '{}'::jsonb`); n != 3 {
		t.Fatal("restore touched issues")
	}
	// the stored snapshot of version 1 is immutable: a second restore of 1 still reads true
	if err = r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) error { return r.svc.Discard(ctx, tx, r.act(lid("wa"))) }); err != nil {
		t.Fatal(err)
	}
	if _, err = r.tx2Version(t, 1); err != nil {
		t.Fatal(err)
	}
}

func (r *mxRig) tx2Version(t *testing.T, n int) (v fieldcfg.VersionRow, err error) {
	err = r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) error {
		var ok bool
		v, ok, err = fieldcfg.PgStore{}.Version(ctx, tx, lid("wa"), n)
		if err == nil && (!ok || !strings.Contains(string(v.Snapshot), `"is_visible": true`)) {
			t.Fatalf("snapshot of version %d changed: %s", n, v.Snapshot)
		}
		return err
	})
	return v, err
}

func TestWritesRefuseUnknownAndArchivedFields(t *testing.T) {
	r := newMxRig(t, true)
	if _, err := r.put(t, fieldcfg.CellsInput{Scope: fieldcfg.ScopeRef{Scope: "workspace"}, Cells: []fieldcfg.CellPatch{{Field: "custom:ghost", Set: map[string]any{"is_visible": true}}}}); err == nil {
		t.Fatal("unknown field accepted")
	}
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+lid("wa").String()+"', false); UPDATE custom_field_defs SET archived_at = now()")
	if _, err := r.put(t, wsCell(map[string]any{"is_visible": true})); err == nil {
		t.Fatal("archived field accepted")
	}
}
