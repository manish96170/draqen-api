//go:build dbtest

package teamtypes_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

type recEmit struct{ types []string }

func (e *recEmit) Emit(_ context.Context, _ db.Tx, ev events.Event) error {
	e.types = append(e.types, ev.Type)
	return nil
}

type fixedMode struct{}

func (fixedMode) TransitionMode(context.Context, db.Querier, uuid.UUID, uuid.UUID) (string, error) {
	return engine.ModeStrict, nil
}

// realService wires every pgx implementation. The events unit needs the boot-time catalogue, so the emitter records instead (the unit has
// its own tests); everything else is the production code.
func realService(t *testing.T) (*teamtypes.Service, *recEmit) {
	t.Helper()
	em := &recEmit{}
	svc, err := teamtypes.New(teamtypes.Deps{Authz: &fakeAuthz{}, Store: teamtypes.PgStore{}, Rebinds: teamtypes.PgRebinds{}, Targets: rebind.PgStatuses{},
		Mode: fixedMode{}, Emit: em, Bump: teamtypes.PgBumper{}})
	if err != nil {
		t.Fatal(err)
	}
	return svc, em
}

func seedIssues(t *testing.T, r *rig, status, cat string, from, n int) {
	t.Helper()
	for i := from; i < from+n; i++ {
		r.exec(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key)
VALUES (gen_random_uuid(), ':WS:', ':T:', `+itoa(i)+`, ':TA:', 'i', '`+status+`', '`+cat+`', 'a')`)
	}
}

func (r *rig) epoch(t *testing.T) (n int64) {
	t.Helper()
	if err := r.tx(t, true, func(ctx context.Context, tx db.Tx) (err error) {
		n, err = engine.PgRepo{}.Workflow(ctx, tx, id("db:ws"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPutAgainstRealTables(t *testing.T) {
	r := newRig(t)
	svc, em := realService(t)
	var res teamtypes.Result
	err := r.tx(t, false, func(ctx context.Context, tx db.Tx) (err error) {
		res, err = svc.Replace(ctx, tx, r.actor("internal"), id("db:t"), teamtypes.Input{ExpectedVersion: 1,
			Items: []teamtypes.ItemInput{item(id("db:ta"), id("db:w1"), true, 2), item(id("db:tb"), id("db:w1"), true, 1)}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.View.Items) != 2 || res.View.Items[0].IssueTypeID != id("db:tb") || res.View.Version != 2 || res.View.TransitionMode != "strict" {
		t.Fatalf("view %+v (picker order is position, then type)", res.View)
	}
	if n := r.epoch(t); n != 2 || len(em.types) < 2 {
		t.Fatalf("epoch %d (one bump per write), events %v", n, em.types)
	}
	err = r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		_, err := svc.Replace(ctx, tx, r.actor("internal"), id("db:t"), teamtypes.Input{ExpectedVersion: 1})
		return err
	})
	if c, _ := code(err); c != apperr.CodeConflict {
		t.Fatalf("stale version: %v", err)
	}
}

func TestPutRefusesForeignReferencesAgainstRealTables(t *testing.T) {
	r := newRig(t)
	svc, _ := realService(t)
	err := r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		_, err := svc.Replace(ctx, tx, r.actor("internal"), id("db:t"), teamtypes.Input{ExpectedVersion: 1,
			Items: []teamtypes.ItemInput{item(id("db:ta"), uuid.New(), true, 1)}})
		return err
	})
	if c, ae := code(err); c != apperr.CodeValidationFailed || ae.Fields[0].Code != "unknown_reference" {
		t.Fatalf("unknown workflow: %v", err)
	}
	err = r.tx(t, false, func(ctx context.Context, tx db.Tx) error {
		_, err := svc.Replace(ctx, tx, r.actor("internal"), uuid.New(), teamtypes.Input{ExpectedVersion: 1})
		return err
	})
	if c, _ := code(err); c != apperr.CodeNotFound {
		t.Fatalf("unknown team: %v", err)
	}
}

func TestPutRebindWithIssuesAgainstRealTables(t *testing.T) {
	r := newRig(t)
	s1a, s1b, s2a, s2b := id("db:s1a"), id("db:s1b"), id("db:s2a"), id("db:s2b")
	seedIssues(t, r, s1a.String(), "unstarted", 1, 3)
	seedIssues(t, r, s1b.String(), "started", 10, 2)
	svc, _ := realService(t)
	version := 1
	put := func(m ...rebind.Pair) (res teamtypes.Result, err error) {
		err = r.tx(t, false, func(ctx context.Context, tx db.Tx) (err error) {
			res, err = svc.Replace(ctx, tx, r.actor("internal"), id("db:t"), teamtypes.Input{ExpectedVersion: version,
				Items: []teamtypes.ItemInput{item(id("db:ta"), id("db:w2"), true, 1, m...)}})
			return err
		})
		return res, err
	}
	_, err := put(rebind.Pair{From: s1a, To: s2a})
	c, ae := code(err)
	rows, _ := ae.Extensions["required_mapping"].([]map[string]any)
	if c != teamtypes.ProblemUnmapped || len(rows) != 1 || rows[0]["from_status_id"] != s1b || rows[0]["issue_count"] != 2 {
		t.Fatalf("409 body: %v", err)
	}
	both := []rebind.Pair{{From: s1a, To: s2a}, {From: s1b, To: s2b}}
	res, err := put(both...)
	if err != nil || res.JobID == uuid.Nil {
		t.Fatalf("complete mapping: %+v %v", res, err)
	}
	if res.View.Items[0].WorkflowID != id("db:w1") {
		t.Fatal("the binding must stay on the old workflow until the job's last batch")
	}
	version = 2 // the first accepted write moved the team version
	if _, err = put(both...); err == nil {
		t.Fatal("an edit while the rebind job is queued must be refused (rebind_in_progress)")
	} else if c, ae = code(err); c != apperr.Code(teamtypes.CodeRebindRunning) || ae.Status != 409 {
		t.Fatalf("second edit: %v", err)
	}
}
