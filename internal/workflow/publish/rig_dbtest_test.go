//go:build dbtest

package publish_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gen/eventcat"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA, wsB = id(1001), id(1002)
	wfA, wfB = id(2001), id(2002)
	admin    = id(3001)
	roleA    = id(4001)
)

func catalogue(typ string) (events.CatEvent, bool) {
	e, ok := eventcat.Lookup(typ)
	if !ok {
		return events.CatEvent{}, false
	}
	return events.CatEvent{Type: e.Type, Visibility: e.Visibility, Idempotency: e.Idempotency, Ordering: e.Ordering, Audit: e.Audit, Topics: e.Topics}, true
}

const seed = `
ALTER TABLE config_epochs NO FORCE ROW LEVEL SECURITY; ALTER TABLE roles NO FORCE ROW LEVEL SECURITY; ALTER TABLE workflows NO FORCE ROW LEVEL SECURITY;
ALTER TABLE statuses NO FORCE ROW LEVEL SECURITY; ALTER TABLE workflow_transitions NO FORCE ROW LEVEL SECURITY; ALTER TABLE config_references NO FORCE ROW LEVEL SECURITY;
ALTER TABLE config_versions NO FORCE ROW LEVEL SECURITY; ALTER TABLE status_deletion_plans NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('%[1]s', 'wa', 'A', '{}'), ('%[2]s', 'wb', 'B', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO config_epochs (workspace_id) VALUES ('%[1]s'), ('%[2]s');
SELECT set_config('app.workspace_id', '%[1]s', false);
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES ('%[9]s', '%[1]s', 'qa', 'QA', 'internal', 'b');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, published_version) VALUES ('%[3]s', '%[1]s', '{"en":"A"}', 'A', 1);
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  ('%[5]s', '%[1]s', '%[3]s', '{"en":"S1"}', 'S1', 'backlog', 'a', true), ('%[6]s', '%[1]s', '%[3]s', '{"en":"S2"}', 'S2', 'started', 'b', false),
  ('%[7]s', '%[1]s', '%[3]s', '{"en":"S3"}', 'S3', 'completed', 'c', false), ('%[8]s', '%[1]s', '%[3]s', '{"en":"S4"}', 'S4', 'canceled', 'd', false);
INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, sort_key) VALUES
  ('%[10]s', '%[1]s', '%[3]s', '%[5]s', '%[6]s', 'e1'), ('%[11]s', '%[1]s', '%[3]s', '%[6]s', '%[7]s', 'e2');
SELECT set_config('app.workspace_id', '%[2]s', false);
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, published_version) VALUES ('%[4]s', '%[2]s', '{"en":"B"}', 'B', 1);
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  ('%[12]s', '%[2]s', '%[4]s', '{"en":"Z"}', 'Z', 'backlog', 'a', true);
`

type rig struct {
	tdb *testkit.TestDB
	h   db.DB
	eng *config.Service
	dom *publish.Domain
	svc *publish.Service
	drf *draft.Service
	sla *fakeSLA
	az  *fakeAuthz
}

func newDBRig(t *testing.T, has bool, atoms ...string) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	tdb.OwnerExec(t, fmt.Sprintf(seed, wsA, wsB, wfA, wfB, id(1), id(2), id(3), id(4), roleA, id(11), id(12), id(21)))
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{tdb: tdb, h: h, sla: &fakeSLA{paused: map[uuid.UUID]bool{}}, az: holds(atoms...)}
	r.dom, err = publish.NewDomain(publish.DomainDeps{Store: publish.PgStore{}, SLA: r.sla, Recompute: publish.JobRecompute{}, Modes: fakeModes{}, Gates: okGates{}, Entitlements: entFake{has}})
	if err != nil {
		t.Fatal(err)
	}
	if r.eng, err = config.New(config.Deps{Domains: []config.Domain{r.dom}, Entitlements: entFake{has}}); err != nil {
		t.Fatal(err)
	}
	if r.svc, err = publish.New(r.az, r.eng, publish.PgStore{}, r.dom, draft.PgLive{}, nil); err != nil {
		t.Fatal(err)
	}
	if r.drf, err = draft.New(r.az, r.eng, draft.PgLive{}, nil); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) ctx(ws uuid.UUID) context.Context {
	a := reqctx.Actor{WorkspaceID: ws, UserID: admin, MemberType: "internal", ActorType: "user"}
	return events.WithDeps(reqctx.WithActor(context.Background(), a), events.Deps{Catalogue: catalogue})
}

func (r *rig) tx(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	return r.h.WithTx(r.ctx(ws), db.TxOptions{Workspace: ws}, fn)
}

func (r *rig) patch(t *testing.T, ops ...draft.Op) config.Draft {
	t.Helper()
	var d config.Draft
	err := r.tx(wsA, func(ctx context.Context, tx db.Tx) error {
		res, err := r.drf.Patch(ctx, tx, draft.PatchInput{WorkflowID: wfA, Ops: ops, By: admin, Actor: reqctx.Actor{WorkspaceID: wsA, UserID: admin}})
		d = res.Draft
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (r *rig) publish(ws, wf uuid.UUID, expected int) (res publish.PublishResult, err error) {
	err = r.tx(ws, func(ctx context.Context, tx db.Tx) error {
		res, err = r.svc.Publish(ctx, tx, publish.PublishInput{WorkflowID: wf, ExpectedDraftVersion: expected, By: admin, Actor: reqctx.Actor{WorkspaceID: ws, UserID: admin}})
		return err
	})
	return res, err
}

func (r *rig) scalar(t *testing.T, ws uuid.UUID, sql string, args ...any) (out string) {
	t.Helper()
	err := r.h.Read(r.ctx(ws), func(ctx context.Context, q db.Querier) error { return q.QueryRow(ctx, sql, args...).Scan(&out) })
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func op(name string, args string) draft.Op { return draft.Op{Op: name, Args: []byte(args)} }

func upd(n int, rest string) draft.Op {
	return op(draft.OpStatusUpdate, `{"id":"`+id(n).String()+`"`+strings.TrimSpace(rest)+`}`)
}
