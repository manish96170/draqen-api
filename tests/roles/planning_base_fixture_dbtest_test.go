//go:build dbtest

package roles

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func planExec(t *testing.T, e *env, ws uuid.UUID, sql string) {
	t.Helper()
	su := e.conn(t, "postgres", "draqen")
	if _, err := su.Exec(context.Background(), strings.ReplaceAll(sql, ":WS:", ws.String())); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

const planFixture = `
INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key, visibility) VALUES (md5(':WS:' || 'pa')::uuid, ':WS:', 'A', 'proj-a', md5(':WS:' || 'ps')::uuid, 'a', 'internal'),
  (md5(':WS:' || 'pb')::uuid, ':WS:', 'B', 'proj-b', md5(':WS:' || 'ps')::uuid, 'b', 'customer_visible'), (md5(':WS:' || 'pc')::uuid, ':WS:', 'C', 'proj-c', md5(':WS:' || 'ps')::uuid, 'c', 'internal');
INSERT INTO cycles (id, workspace_id, team_id, number, starts_at, ends_at, cooldown_ends_at) VALUES (md5(':WS:' || 'cy1')::uuid, ':WS:', md5(':WS:' || 't1')::uuid, 1, '2030-01-01', '2030-01-14', '2030-01-15');
INSERT INTO dashboards (id, workspace_id, kind, name, owner_id, scope, sort_key) VALUES (md5(':WS:' || 'db')::uuid, ':WS:', 'custom', 'D', md5(':WS:' || 'u3')::uuid, 'personal', 'a');
INSERT INTO documents (id, workspace_id, scope_type, sort_key) VALUES (md5(':WS:' || 'doc')::uuid, ':WS:', 'workspace', 'a');
INSERT INTO release_pipelines (id, workspace_id, name, kind, scope_type, sort_key) VALUES (md5(':WS:' || 'rp')::uuid, ':WS:', 'RP', 'continuous', 'workspace', 'a');
INSERT INTO versions (id, workspace_id, scope_type, name, sort_key) VALUES (md5(':WS:' || 'v')::uuid, ':WS:', 'workspace', 'v', 'a');
INSERT INTO releases (id, workspace_id, version_id, title, slug, audience) VALUES (md5(':WS:' || 'rel')::uuid, ':WS:', md5(':WS:' || 'v')::uuid, 'R', 'rel-' || ':WS:', 'internal');
`

func (e *env) planFixture(t *testing.T) {
	t.Helper()
	e.issuesFixtureRows(t)
	for _, ws := range []uuid.UUID{wsA, wsB} {
		planExec(t, e, ws, planFixture)
	}
}

func expectRefused(t *testing.T, what string, err error, states ...string) {
	t.Helper()
	got := sqlState(err)
	for _, s := range states {
		if got == s {
			return
		}
	}
	t.Errorf("%s: sqlstate %q (%v), want one of %v", what, got, err, states)
}

func suLitErr(su interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, q string, ws uuid.UUID) error {
	_, err := su.Exec(context.Background(), strings.ReplaceAll(q, "$1", "'"+ws.String()+"'"))
	return err
}

func suLit(t *testing.T, su interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, q string, ws uuid.UUID) {
	t.Helper()
	if err := suLitErr(su, q, ws); err != nil {
		t.Fatal(err)
	}
}
