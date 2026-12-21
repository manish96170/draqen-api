//go:build dbtest

package rebind_test

import (
	"context"
	"strconv"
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

const seed = `
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u@example.test', 'U', now());
INSERT INTO workspaces (id, slug, name, mode, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', 'cross_company', '{"v": 1}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO config_epochs (workspace_id) VALUES (':WS:');
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':T:', ':WS:', 'ONE', 'One', 'a');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':TA:', ':WS:', 'bug', '{"en":"Bug"}', '{"en":"Bugs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default) VALUES (':W1:', ':WS:', '{"en":"One"}', 'One'), (':W2:', ':WS:', '{"en":"Two"}', 'Two');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, sort_key, is_default) VALUES
  (':S1A:', ':WS:', ':W1:', '{"en":"A"}', 'A', 'unstarted', 'a', true), (':S1B:', ':WS:', ':W1:', '{"en":"B"}', 'B', 'started', 'b', false),
  (':S2A:', ':WS:', ':W2:', '{"en":"A"}', 'A', 'unstarted', 'a', true), (':S2B:', ':WS:', ':W2:', '{"en":"B"}', 'B', 'started', 'b', false);
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id, position) VALUES (':WS:', ':T:', ':TA:', ':W1:', 1);
`

func lit(l string) string { return id("db:" + l).String() }

type rig struct {
	h    db.DB
	tdb  *testkit.TestDB
	repl *strings.Replacer
}

func newRig(t testing.TB) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(context.Background(), db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, repl: strings.NewReplacer(":WS:", lit("ws"), ":U:", lit("u"), ":T:", lit("t"), ":TA:", lit("ta"), ":W1:", lit("w1"), ":W2:", lit("w2"),
		":S1A:", lit("s1a"), ":S1B:", lit("s1b"), ":S2A:", lit("s2a"), ":S2B:", lit("s2b"))}
	r.exec(t, seed)
	return r
}

func (r *rig) exec(t testing.TB, sql string) {
	t.Helper()
	r.tdb.OwnerExec(t, r.repl.Replace("SELECT set_config('app.workspace_id', ':WS:', false);\n"+sql))
}

func (r *rig) issues(t testing.TB, status string, cat string, from, n int) {
	t.Helper()
	for i := from; i < from+n; i++ {
		r.exec(t, `INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key)
VALUES (gen_random_uuid(), ':WS:', ':T:', `+strconv.Itoa(i)+`, ':TA:', 'i', '`+status+`', '`+cat+`', 'a')`)
	}
}

func (r *rig) ctx() context.Context {
	u := id("db:u")
	return reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: id("db:ws"), UserID: u, ActorID: u, MemberType: "internal", ActorType: "system"})
}

func (r *rig) count(t testing.TB, where string) (n int) {
	t.Helper()
	err := r.h.WithTx(r.ctx(), db.TxOptions{ReadOnly: true, Workspace: id("db:ws")}, func(ctx context.Context, tx db.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM issues WHERE workspace_id = $1 AND `+where, id("db:ws")).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

var _ = uuid.Nil
