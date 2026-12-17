//go:build dbtest

package lifecycle_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func did(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte("lc:"+tag)) }

// seed: one workspace, one team, one issue type, three workflows (free, bound by a team_issue_types row, default of the team).
const seed = `
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u@example.test', 'U', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', 'cross_company', '{"v": 1}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO config_epochs (workspace_id) VALUES (':WS:');
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':T:', ':WS:', 'ONE', 'One', 'a');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':TA:', ':WS:', 'bug', '{"en":"Bug"}', '{"en":"Bugs"}'), (':TB:', ':WS:', 'task', '{"en":"Task"}', '{"en":"Tasks"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (':FREE:', ':WS:', '{"en":"Free"}', 'Free'), (':BOUND:', ':WS:', '{"en":"Bound"}', 'Bound'), (':DEF:', ':WS:', '{"en":"Def"}', 'Def');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id, position) VALUES (':WS:', ':T:', ':TA:', ':BOUND:', 1);
UPDATE teams SET default_workflow_id = ':DEF:' WHERE id = ':T:';
`

type rig struct {
	h    db.DB
	tdb  *testkit.TestDB
	repl *strings.Replacer
}

func lit(l string) string { return did(l).String() }

func newRig(t testing.TB) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 4, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, repl: strings.NewReplacer(":WS:", lit("ws"), ":U:", lit("u"), ":T:", lit("t"), ":TA:", lit("ta"), ":TB:", lit("tb"), ":FREE:", lit("free"), ":BOUND:", lit("bound"), ":DEF:", lit("def"))}
	r.tdb.OwnerExec(t, r.repl.Replace("SELECT set_config('app.workspace_id', ':WS:', false);\n"+seed))
	return r
}

func (r *rig) actor() reqctx.Actor {
	u := did("u")
	return reqctx.Actor{WorkspaceID: did("ws"), UserID: u, ActorID: u, MemberType: "internal", ActorType: "user"}
}

func (r *rig) tx(t testing.TB, ro bool, fn func(context.Context, db.Tx) error) error {
	t.Helper()
	ctx := reqctx.WithActor(context.Background(), r.actor())
	return r.h.WithTx(ctx, db.TxOptions{ReadOnly: ro, Workspace: did("ws")}, fn)
}
