//go:build dbtest

package gates_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (':WF:', ':WS:', '{"en":"W"}', 'W');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  (':S1:', ':WS:', ':WF:', '{"en":"A"}', 'A', 'unstarted', 'a', true),
  (':S2:', ':WS:', ':WF:', '{"en":"B"}', 'B', 'started', 'b', false);
INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, sort_key, is_enabled) VALUES
  (':E1:', ':WS:', ':WF:', ':S1:', ':S2:', 'a', true),
  (':E2:', ':WS:', ':WF:', NULL, ':S2:', 'b', true);
INSERT INTO workflow_gates (id, workspace_id, workflow_id, transition_id, gate_type, config, position, is_enabled, message_i18n) VALUES
  (':G1:', ':WS:', ':WF:', ':E1:', 'comment_required', '{"min_length":5}', 2, true, '{"en":"Say why"}'),
  (':G2:', ':WS:', ':WF:', ':E2:', 'pr_merged', '{}', 1, true, NULL),
  (':G3:', ':WS:', ':WF:', ':E2:', 'comment_required', '{}', 3, false, NULL);
`

type rig struct {
	h   db.DB
	tdb *testkit.TestDB
	ws  uuid.UUID
	tag string
}

func newRig(t *testing.T, tag string) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, ws: id(tag + "ws"), tag: tag}
	r.seed(t, r.ws, tag)
	return r
}

func (r *rig) seed(t *testing.T, ws uuid.UUID, tag string) {
	t.Helper()
	rp := strings.NewReplacer(":WS:", ws.String(), ":WF:", id(tag+"wf").String(), ":S1:", id(tag+"s1").String(), ":S2:", id(tag+"s2").String(),
		":E1:", id(tag+"e1").String(), ":E2:", id(tag+"e2").String(), ":G1:", id(tag+"g1").String(), ":G2:", id(tag+"g2").String(), ":G3:", id(tag+"g3").String())
	r.tdb.OwnerExec(t, rp.Replace(seedTmpl))
}

func (r *rig) ctx(ws uuid.UUID) context.Context {
	c := reqctx.WithActor(bg, reqctx.Actor{WorkspaceID: ws, UserID: id("user"), ActorID: id("user"), MemberType: "internal", ActorType: "user"})
	return events.WithDeps(c, events.Deps{Catalogue: catalogue})
}

func (r *rig) read(t *testing.T, ws uuid.UUID, fn func(ctx context.Context, q db.Querier) error) {
	t.Helper()
	if err := r.h.WithTx(r.ctx(ws), db.TxOptions{ReadOnly: true, Workspace: ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

func catalogue(typ string) (events.CatEvent, bool) {
	if typ == "gate.failed" {
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "N", Ordering: "I"}, true
	}
	switch typ {
	case "gate.overridden":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "N", Ordering: "I", Audit: true}, true
	case "gate.bypassed":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "N", Ordering: "J", Audit: true}, true
	case "gate.bypass_recorded":
		return events.CatEvent{Type: typ, Visibility: "internal", Idempotency: "T", Ordering: "W", Audit: true}, true
	}
	return events.CatEvent{}, false
}
