//go:build dbtest

package engine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

// BenchmarkCheckChangeDB is CheckChange over a real database with a warm cache: it adds the epoch read, the FOR KEY SHARE status lock, the
// edge loader of the gate evaluator and the holdings reads of an ACL edge. Nothing here asserts time; the p95 < 5 ms target is read from the report.
func BenchmarkCheckChangeDB(b *testing.B) {
	r := newDBRig(b)
	r.exec(b, `INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, access_mode, sort_key) VALUES
  ('`+lit("e1")+`', ':WS:', ':WF:', ':S0:', ':S1:', 'restricted', 'a');
INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id, effect) VALUES (gen_random_uuid(), ':WS:', '`+lit("e1")+`', 'role', ':RQA:', 'allow');`)
	ev, err := gates.NewEvaluator(gates.Launch(gates.Deps{}), gates.PgLoader{}, nopMatcher{}, nopPolicy{})
	if err != nil {
		b.Fatal(err)
	}
	inherit := func(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) { return true, nil }
	hold, err := engine.NewPgHoldings(inherit)
	if err != nil {
		b.Fatal(err)
	}
	svc, err := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fakeMode("strict"), Holdings: hold, Gates: ev})
	if err != nil {
		b.Fatal(err)
	}
	in := engine.ChangeInput{TeamID: dteam, IssueTypeID: acltest.ID("type"), IssueID: acltest.ID("issue"), FromStatusID: &dS[0], ToStatusID: dS[1], Actor: r.actor(acltest.UserQA), Via: "ui"}
	b.ReportAllocs()
	for b.Loop() {
		err := r.h.WithTx(reqctxFor(r, acltest.UserQA), db.TxOptions{Workspace: dws}, func(ctx context.Context, tx db.Tx) error {
			d, err := svc.CheckChange(ctx, tx, in)
			if err == nil && !d.Allowed {
				b.Fatalf("%+v", d)
			}
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}
