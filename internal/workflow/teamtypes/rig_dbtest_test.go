//go:build dbtest

package teamtypes_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

// seed: one workspace, one team, two issue types, two workflows of two statuses each, type A enabled in the team on workflow one.
const seed = `
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u@example.test', 'U', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', 'cross_company', '{"v": 1}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO config_epochs (workspace_id) VALUES (':WS:');
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key) VALUES (':R:', ':WS:', 'developer', 'Dev', 'internal', 'a');
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':T:', ':WS:', 'ONE', 'One', 'a');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':TA:', ':WS:', 'bug', '{"en":"Bug"}', '{"en":"Bugs"}'), (':TB:', ':WS:', 'task', '{"en":"Task"}', '{"en":"Tasks"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (':W1:', ':WS:', '{"en":"One"}', 'One'), (':W2:', ':WS:', '{"en":"Two"}', 'Two');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  (':S1A:', ':WS:', ':W1:', '{"en":"A"}', 'A', 'unstarted', 'a', true), (':S1B:', ':WS:', ':W1:', '{"en":"B"}', 'B', 'started', 'b', false),
  (':S2A:', ':WS:', ':W2:', '{"en":"A"}', 'A', 'unstarted', 'a', true), (':S2B:', ':WS:', ':W2:', '{"en":"B"}', 'B', 'started', 'b', false);
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id, position) VALUES (':WS:', ':T:', ':TA:', ':W1:', 1);
`

type rig struct {
	h    db.DB
	tdb  *testkit.TestDB
	repl *strings.Replacer
}

func lit(l string) string { return id("db:" + l).String() }

func newRig(t testing.TB) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, repl: strings.NewReplacer(":WS:", lit("ws"), ":U:", lit("u"), ":R:", lit("r"), ":T:", lit("t"), ":TA:", lit("ta"), ":TB:", lit("tb"),
		":W1:", lit("w1"), ":W2:", lit("w2"), ":S1A:", lit("s1a"), ":S1B:", lit("s1b"), ":S2A:", lit("s2a"), ":S2B:", lit("s2b"))}
	r.exec(t, seed)
	return r
}

func (r *rig) exec(t testing.TB, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, r.repl.Replace("SELECT set_config('app.workspace_id', ':WS:', false);\n"+sql))
}

func (r *rig) actor(mt reqctx.MemberType) reqctx.Actor {
	u := id("db:u")
	return reqctx.Actor{WorkspaceID: id("db:ws"), UserID: u, ActorID: u, MemberType: mt, ActorType: "user"}
}

func (r *rig) tx(t testing.TB, ro bool, fn func(context.Context, db.Tx) error) error {
	t.Helper()
	ctx := reqctx.WithActor(context.Background(), r.actor("internal"))
	return r.h.WithTx(ctx, db.TxOptions{ReadOnly: ro, Workspace: id("db:ws")}, fn)
}

func itoa(i int) string { return strconv.Itoa(i) }
