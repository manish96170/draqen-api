//go:build dbtest

package draft_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var (
	wsA, wsB = id(1001), id(1002)
	wfA, wfB = id(2001), id(2002)
	admin    = id(3001)
)

// wfDomain is the workflow plug-in stand-in: the live snapshot is the F06-05 unit's job, here it is the base document.
type wfDomain struct{ live json.RawMessage }

func (wfDomain) Name() string           { return "workflow" }
func (wfDomain) EntitlementKey() string { return "" }
func (d wfDomain) Snapshot(context.Context, db.Querier, uuid.UUID, config.Subject) (json.RawMessage, error) {
	return d.live, nil
}
func (wfDomain) Validate(context.Context, db.Querier, uuid.UUID, config.Subject, json.RawMessage) (config.Validation, error) {
	return config.Validation{OK: true}, nil
}
func (wfDomain) Apply(context.Context, db.Tx, *events.Unit, uuid.UUID, config.Subject, json.RawMessage, json.RawMessage) (config.Applied, error) {
	return config.Applied{}, nil
}

type rig struct {
	tdb *testkit.TestDB
	h   db.DB
	svc *draft.Service
}

const seed = `
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workflows NO FORCE ROW LEVEL SECURITY;
ALTER TABLE statuses NO FORCE ROW LEVEL SECURITY;
ALTER TABLE status_deletion_plans NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES ('%[1]s', 'wa', 'A', '{}'), ('%[2]s', 'wb', 'B', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES ('%[3]s', '%[1]s', '{"en":"A"}', 'A'), ('%[4]s', '%[2]s', '{"en":"B"}', 'B');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  ('%[5]s', '%[1]s', '%[3]s', '{"en":"x"}', 'x', 'backlog', 'a', true), ('%[6]s', '%[1]s', '%[3]s', '{"en":"y"}', 'y', 'started', 'b', false),
  ('%[7]s', '%[2]s', '%[4]s', '{"en":"z"}', 'z', 'backlog', 'a', true);
INSERT INTO status_deletion_plans (id, workspace_id, workflow_id, status_id, replacements, status, requested_by_id) VALUES
  ('%[8]s', '%[1]s', '%[3]s', '%[6]s', '{}', 'completed', '%[9]s'), ('%[10]s', '%[1]s', '%[3]s', '%[5]s', '{}', 'planned', '%[9]s');
ALTER TABLE workflows FORCE ROW LEVEL SECURITY;
ALTER TABLE statuses FORCE ROW LEVEL SECURITY;
ALTER TABLE status_deletion_plans FORCE ROW LEVEL SECURITY;
`

func newRig(t *testing.T) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	tdb.OwnerExec(t, fmt.Sprintf(seed, wsA, wsB, wfA, wfB, id(11), id(12), id(13), id(14), admin, id(15)))
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	empty, _ := draft.Encode(draft.Doc{V: 1, Statuses: []draft.Status{
		{ID: id(11), NameI18n: map[string]string{"en": "x"}, Category: "backlog", Color: "#8A8F98", IsDefault: true, SortKey: "a"},
		{ID: id(12), NameI18n: map[string]string{"en": "y"}, Category: "started", Color: "#8A8F98", SortKey: "b"}}})
	eng, err := config.New(config.Deps{Domains: []config.Domain{wfDomain{live: empty}}})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := draft.New(allowAll{}, eng, draft.PgLive{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &rig{tdb: tdb, h: h, svc: svc}
}

func (r *rig) tx(ws uuid.UUID, fn func(ctx context.Context, tx db.Tx) error) error {
	ctx := reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws, UserID: admin, MemberType: "internal", ActorType: "user"})
	return r.h.WithTx(ctx, db.TxOptions{Workspace: ws}, fn)
}

func (r *rig) patch(ws, wf uuid.UUID, ev int, ops ...draft.Op) (res draft.Result, err error) {
	err = r.tx(ws, func(ctx context.Context, tx db.Tx) error {
		var e error
		res, e = r.svc.Patch(ctx, tx, draft.PatchInput{WorkflowID: wf, ExpectedVersion: ev, Ops: ops, By: admin})
		return e
	})
	return res, err
}
