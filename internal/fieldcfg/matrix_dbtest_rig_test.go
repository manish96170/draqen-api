//go:build dbtest

package fieldcfg_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/fieldcfg"
	"github.com/manish96170/draqen-api/internal/fields"
	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type allowAll struct{ authz.Authorizer }

func (allowAll) Require(context.Context, reqctx.Actor, string, authz.Scope, bool) error { return nil }

func cat(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	if !ok {
		return events.CatEvent{}, false
	}
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, true
}

const mxSeed = `
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':IT:', ':WA:', 'bug', '{"en":"B"}', '{"en":"Bs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, seed_key) VALUES (':WF:', ':WA:', '{"en":"S"}', 'S', 'software');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, is_default, sort_key) VALUES
  (':ST:', ':WA:', ':WF:', '{"en":"S"}', 'S', 'unstarted', true, 'a');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WA:', ':TA:', ':IT:', ':WF:');
INSERT INTO team_counters (workspace_id, team_id, next_number) VALUES (':WA:', ':TA:', 100);
INSERT INTO custom_field_defs (id, workspace_id, key, type, name_i18n, type_config, sort_key) VALUES (':F:', ':WA:', 'env', 'text', '{"en":"Env"}', '{"v":1}', 'a');
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, custom)
SELECT md5(':WA:i' || g)::uuid, ':WA:', ':TA:', g, ':IT:', 'i' || g, ':ST:', 'unstarted', 'k' || g, CASE WHEN g <= 2 THEN jsonb_build_object(':F:', 'x') ELSE '{}'::jsonb END
FROM generate_series(1, 5) g;
`

type mxRig struct {
	*dbRig
	svc *fieldcfg.MatrixService
	dom *fieldcfg.Domain
}

func newMxRig(t *testing.T, plus bool) *mxRig {
	t.Helper()
	r := &mxRig{dbRig: newDBRig(t)}
	rep := strings.NewReplacer(":WA:", lid("wa").String(), ":TA:", lid("ta").String(), ":IT:", lid("it").String(), ":WF:", lid("wf").String(), ":ST:", lid("st").String(), ":F:", lid("f").String())
	r.tdb.OwnerExec(t, "SELECT set_config('app.workspace_id', '"+lid("wa").String()+"', false);\n"+rep.Replace(mxSeed))
	ent := &testkit.Entitlements{Keys: map[string]bool{"draft_publish": plus}}
	var err error
	r.dom, err = fieldcfg.NewDomain(fieldcfg.DomainDeps{Store: fieldcfg.PgStore{}, Defaults: fields.DefaultChecker{}, Jobs: fieldcfg.PgJobs{}, Entitlements: ent})
	if err != nil {
		t.Fatal(err)
	}
	eng, err := config.New(config.Deps{Domains: []config.Domain{r.dom}, Entitlements: ent})
	if err != nil {
		t.Fatal(err)
	}
	if r.svc, err = fieldcfg.NewMatrixService(fieldcfg.MatrixDeps{Authz: allowAll{}, Engine: eng, Domain: r.dom, Entitlements: ent}); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *mxRig) tx(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	a := reqctx.Actor{WorkspaceID: ws, UserID: lid("u"), ActorID: lid("u"), MemberType: "internal", ActorType: "user"}
	ctx := events.WithDeps(reqctx.WithActor(context.Background(), a), events.Deps{Catalogue: cat})
	return r.h.WithTx(ctx, db.TxOptions{Workspace: ws}, fn)
}

func (r *mxRig) act(ws uuid.UUID) reqctx.Actor {
	return reqctx.Actor{WorkspaceID: ws, UserID: lid("u"), ActorID: lid("u"), MemberType: "internal", ActorType: "user"}
}

func (r *mxRig) put(t *testing.T, in fieldcfg.CellsInput) (res fieldcfg.DraftResult, err error) {
	t.Helper()
	err = r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) error {
		res, err = r.svc.PutCells(ctx, tx, r.act(lid("wa")), in)
		return err
	})
	return res, err
}

func (r *mxRig) publish(t *testing.T, ver int) (res fieldcfg.PublishResult, err error) {
	t.Helper()
	err = r.tx(lid("wa"), func(ctx context.Context, tx db.Tx) error {
		res, err = r.svc.Publish(ctx, tx, r.act(lid("wa")), fieldcfg.PublishInput{ExpectedDraftVersion: ver})
		return err
	})
	return res, err
}

func (r *mxRig) count(t *testing.T, sql string) (n int) {
	t.Helper()
	err := r.h.WithTx(reqctx.WithActor(context.Background(), r.act(lid("wa"))), db.TxOptions{ReadOnly: true, Workspace: lid("wa")}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, sql).Scan(&n)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func ptr[T any](v T) *T { return &v }

func wsCell(set map[string]any) fieldcfg.CellsInput {
	return fieldcfg.CellsInput{Scope: fieldcfg.ScopeRef{Scope: "workspace"}, Cells: []fieldcfg.CellPatch{{Field: "custom:env", Set: set}}}
}
