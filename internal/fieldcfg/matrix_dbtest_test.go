//go:build dbtest

package fieldcfg_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestDraftPublishWritesRowsBumpsEpochAndEnqueuesRecompute(t *testing.T) {
	r := newMxRig(t, true)
	res, err := r.put(t, wsCell(map[string]any{"is_visible": true, "required_mode": "always"}))
	if err != nil || res.Draft == nil || res.Published {
		t.Fatalf("%v %+v", err, res)
	}
	if n := r.count(t, `SELECT count(*) FROM field_configs`); n != 0 {
		t.Fatalf("a draft wrote %d live rows", n)
	}
	// the matrix shows the draft overlay as dirty
	var m fieldcfg.Matrix
	if err = r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) error {
		var e error
		m, e = r.svc.GetMatrix(ctx, tx, r.act(lid("wa")), fieldcfg.ScopeRef{Scope: "workspace"}, "", "")
		return e
	}); err != nil || m.Draft == nil || m.Draft.ChangedCells != 1 {
		t.Fatalf("%v %+v", err, m.Draft)
	}
	before := r.count(t, `SELECT fields_epoch::int FROM config_epochs`)
	pub, err := r.publish(t, res.Draft.Version)
	if err != nil || pub.Outcome != config.OutcomePublished || pub.Number != 1 {
		t.Fatalf("%v %+v", err, pub)
	}
	if n := r.count(t, `SELECT count(*) FROM field_configs WHERE required_mode = 'always' AND is_visible`); n != 1 {
		t.Fatalf("rows %d", n)
	}
	if after := r.count(t, `SELECT fields_epoch::int FROM config_epochs`); after != before+1 {
		t.Fatalf("epoch %d -> %d", before, after)
	}
	if n := r.count(t, `SELECT count(*) FROM jobs WHERE kind = 'fields.recompute'`); n != 1 {
		t.Fatalf("recompute jobs %d", n)
	}
	if n := r.count(t, `SELECT count(*) FROM config_references WHERE referrer_type = 'field_config' AND target_type = 'field'`); n != 1 {
		t.Fatalf("references %d", n)
	}
	if n := r.count(t, `SELECT count(*) FROM audit_log WHERE action = 'field_config.updated'`); n != 1 {
		t.Fatalf("audit rows %d", n)
	}
}

func TestResetDeletesTheRowAtPublish(t *testing.T) {
	r := newMxRig(t, true)
	res, _ := r.put(t, wsCell(map[string]any{"is_visible": true}))
	if _, err := r.publish(t, res.Draft.Version); err != nil {
		t.Fatal(err)
	}
	team := fieldcfg.CellsInput{Scope: fieldcfg.ScopeRef{Scope: "team", Team: ptr(lid("ta"))}, Cells: []fieldcfg.CellPatch{{Field: "custom:env", Set: map[string]any{"is_visible": false}}}}
	res, err := r.put(t, team)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.publish(t, res.Draft.Version); err != nil || r.count(t, `SELECT count(*) FROM field_configs`) != 2 {
		t.Fatalf("%v", err)
	}
	team.Cells = []fieldcfg.CellPatch{{Field: "custom:env", Reset: true}}
	res, err = r.put(t, team)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.publish(t, res.Draft.Version); err != nil {
		t.Fatal(err)
	}
	if n := r.count(t, `SELECT count(*) FROM field_configs`); n != 1 {
		t.Fatalf("rows after reset: %d", n)
	}
	if n := r.count(t, `SELECT count(*) FROM field_configs WHERE team_id IS NOT NULL`); n != 0 {
		t.Fatal("the team row survived the reset")
	}
	if n := r.count(t, `SELECT count(*) FROM config_references WHERE referrer_type = 'field_config'`); n != 1 {
		t.Fatalf("references of the deleted row linger: %d", n)
	}
}

func TestViolationCountIsAWarningAndExistingIssuesAreUntouched(t *testing.T) {
	r := newMxRig(t, true)
	if _, err := r.put(t, wsCell(map[string]any{"required_mode": "always"})); err != nil {
		t.Fatal(err)
	}
	var rep fieldcfg.Report
	if err := r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) error {
		var e error
		rep, e = r.svc.Validate(ctx, tx, r.act(lid("wa")))
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if !rep.OK() || len(rep.Resolutions) != 1 || rep.Resolutions[0].Count != 3 {
		t.Fatalf("%+v", rep)
	}
	res, _ := r.put(t, wsCell(map[string]any{"required_mode": "always"}))
	if _, err := r.publish(t, res.Draft.Version); err != nil {
		t.Fatalf("the violation count must not block the publish: %v", err)
	}
	if n := r.count(t, `SELECT count(*) FROM issues WHERE custom = '{}'::jsonb`); n != 3 {
		t.Fatalf("publish changed issues: %d", n)
	}
}

var _ = time.Second
var _ = clock.System
