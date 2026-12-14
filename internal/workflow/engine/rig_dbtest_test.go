//go:build dbtest

package engine_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

func TestMain(m *testing.M) { testkit.Main(m) }

// seedTmpl is one workspace with identity (users, roles, members, two teams, a group), one issue type and one workflow of three statuses
// bound to team one. :X: tokens are replaced by uuid literals.
const seedTmpl = `
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES
  (':UDEV:', 'human', 'dev@example.test', 'Dev', now()), (':UQA:', 'human', 'qa@example.test', 'QA', now()), (':UNOBODY:', 'human', 'nobody@example.test', 'Nobody', now()),
  (':UCUST:', 'human', 'cust@example.test', 'Cust', now()), (':UGONE:', 'human', 'gone@example.test', 'Gone', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', 'cross_company', '{"v": 1}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO config_epochs (workspace_id) VALUES (':WS:');
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES
  (':RDEV:', ':WS:', 'developer', 'Dev', 'internal', 'a'), (':RQA:', ':WS:', 'qa', 'QA', 'internal', 'b'), (':RVIEW:', ':WS:', 'viewer', 'Viewer', 'internal', 'c'),
  (':RCUST:', ':WS:', 'customer_user', 'Cust', 'customer', 'd');
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at) VALUES
  (gen_random_uuid(), ':WS:', ':UDEV:', 'internal', ':RDEV:', 'active', now()), (gen_random_uuid(), ':WS:', ':UQA:', 'internal', ':RQA:', 'active', now()),
  (gen_random_uuid(), ':WS:', ':UNOBODY:', 'internal', ':RVIEW:', 'active', now()), (gen_random_uuid(), ':WS:', ':UCUST:', 'customer', ':RCUST:', 'active', now()),
  (gen_random_uuid(), ':WS:', ':UGONE:', 'internal', ':RVIEW:', 'suspended', now());
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':TP:', ':WS:', 'PAR', 'Parent', '0'), (':T1:', ':WS:', 'ONE', 'One', 'a'), (':T2:', ':WS:', 'TWO', 'Two', 'b');
UPDATE teams SET parent_team_id = ':TP:' WHERE id = ':T1:';
INSERT INTO team_closure (workspace_id, ancestor_id, descendant_id, depth) VALUES (':WS:', ':TP:', ':TP:', 0), (':WS:', ':T1:', ':T1:', 0), (':WS:', ':T2:', ':T2:', 0), (':WS:', ':TP:', ':T1:', 1);
INSERT INTO groups (id, workspace_id, name) VALUES (':GOPS:', ':WS:', 'Ops');
INSERT INTO group_members (workspace_id, group_id, user_id, member_type) VALUES (':WS:', ':GOPS:', ':UQA:', 'internal');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':IT:', ':WS:', 'bug', '{"en":"Bug"}', '{"en":"Bugs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (':WF:', ':WS:', '{"en":"W"}', 'W');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  (':S0:', ':WS:', ':WF:', '{"en":"A"}', 'A', 'unstarted', 'a', true), (':S1:', ':WS:', ':WF:', '{"en":"B"}', 'B', 'started', 'b', false),
  (':S2:', ':WS:', ':WF:', '{"en":"C"}', 'C', 'completed', 'c', false);
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', ':T1:', ':IT:', ':WF:');
`

type dbRig struct {
	h    db.DB
	tdb  *testkit.TestDB
	repl *strings.Replacer
}

func lit(label string) string { return acltest.ID(label).String() }

func newDBRig(t testing.TB) *dbRig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &dbRig{h: h, tdb: tdb, repl: strings.NewReplacer(":WS:", lit("ws"), ":UDEV:", lit(acltest.UserDev), ":UQA:", lit(acltest.UserQA), ":UNOBODY:", lit(acltest.UserNobody),
		":UCUST:", lit(acltest.UserCustomer), ":UGONE:", lit(acltest.UserGone), ":RDEV:", lit(acltest.RoleDev), ":RQA:", lit(acltest.RoleQA), ":RVIEW:", lit("role-view"),
		":RCUST:", lit("role-cust"), ":T1:", lit("team1"), ":TP:", lit("team-parent"), ":T2:", lit("team2"), ":GOPS:", lit(acltest.GroupOps), ":IT:", lit("type"), ":WF:", lit("wf"),
		":S0:", lit("s0"), ":S1:", lit("s1"), ":S2:", lit("s2"))}
	r.exec(t, seedTmpl)
	return r
}

func (r *dbRig) exec(t testing.TB, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, r.repl.Replace("SELECT set_config('app.workspace_id', ':WS:', false);\n"+sql))
}

func (r *dbRig) actor(user string) reqctx.Actor {
	u := acltest.ID(user)
	return reqctx.Actor{WorkspaceID: acltest.ID("ws"), UserID: u, ActorID: u, MemberType: "internal", ActorType: "user"}
}

func (r *dbRig) within(readOnly bool) func(func(context.Context, db.Querier) error) error {
	ws := acltest.ID("ws")
	return func(fn func(context.Context, db.Querier) error) error {
		ctx := reqctx.WithActor(context.Background(), r.actor(acltest.UserDev))
		return r.h.WithTx(ctx, db.TxOptions{ReadOnly: readOnly, Workspace: ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx) })
	}
}
