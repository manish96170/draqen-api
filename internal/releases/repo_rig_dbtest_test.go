//go:build dbtest

package releases_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
	"github.com/manish96170/draqen-api/internal/releases"
)

func TestMain(m *testing.M) { testkit.Main(m) }

var bg = context.Background()

func id(tag string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tag)) }

const seedTmpl = `
SELECT set_config('app.workspace_id', ':WS:', false);
ALTER TABLE workspaces NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
INSERT INTO users (id, kind, email, name, claimed_at) VALUES (':U:', 'human', 'u-:WS:@example.test', 'U', now());
INSERT INTO workspaces (id, slug, name, security_policy) VALUES (':WS:', 'w-' || replace(':WS:', '-', ''), 'W', '{}');
ALTER TABLE workspaces FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
INSERT INTO roles (id, workspace_id, system_key, name, member_type, sort_key, is_protected) VALUES (':R:', ':WS:', 'developer', 'Dev', 'internal', 'a', false);
INSERT INTO workspace_members (id, workspace_id, user_id, member_type, role_id, status, joined_at) VALUES (md5(':WS:' || 'm')::uuid, ':WS:', ':U:', 'internal', ':R:', 'active', now());
INSERT INTO teams (id, workspace_id, key, name, sort_key) VALUES (':T1:', ':WS:', 'AAA', 'A', 'a'), (':T2:', ':WS:', 'BBB', 'B', 'b');
INSERT INTO teams (id, workspace_id, key, name, sort_key, is_private) VALUES (':TP:', ':WS:', 'PRV', 'Private', 'c', true);
INSERT INTO projects (id, workspace_id, name, slug, status_id, sort_key) VALUES (':P1:', ':WS:', 'Px', 'px-project', gen_random_uuid(), 'a'), (':P2:', ':WS:', 'Py', 'py-project', gen_random_uuid(), 'b');
INSERT INTO issue_types (id, workspace_id, key, name, plural_name) VALUES (':IT:', ':WS:', 'bug', '{"en": "Bug"}', '{"en": "Bugs"}');
INSERT INTO workflows (id, workspace_id, name_i18n, name_default, seed_key) VALUES (':WF:', ':WS:', '{"en": "Software"}', 'Software', 'software');
INSERT INTO statuses (id, workspace_id, workflow_id, name_i18n, name_default, category, is_default, sort_key) VALUES
  (':ST1:', ':WS:', ':WF:', '{"en": "Backlog"}', 'Backlog', 'backlog', true, 'a'), (':ST2:', ':WS:', ':WF:', '{"en": "In progress"}', 'In progress', 'started', false, 'b'),
  (':ST3:', ':WS:', ':WF:', '{"en": "Done"}', 'Done', 'completed', false, 'c');
INSERT INTO team_issue_types (workspace_id, team_id, issue_type_id, workflow_id) VALUES (':WS:', ':T1:', ':IT:', ':WF:'), (':WS:', ':T2:', ':IT:', ':WF:'), (':WS:', ':TP:', ':IT:', ':WF:');
INSERT INTO security_levels (id, workspace_id, key, name, created_by_id) VALUES (':SL:', ':WS:', 'secret', '{"en": "Secret"}', ':U:');
`

// rig is one tenant in a fresh database clone: teams T1, T2 and the private TP, projects P1 and P2, one issue type.
type rig struct {
	h                      db.DB
	tdb                    *testkit.TestDB
	ws, t1, t2, tp, p1, p2 uuid.UUID
	store                  releases.PgStore
	ctx                    context.Context
	member, itype, level   uuid.UUID
	tag                    string
}

func newRig(t *testing.T, tag string) *rig {
	t.Helper()
	tdb := testkit.NewDB(t)
	h, err := db.Open(bg, db.Config{Mode: db.ModePG, Profile: db.ProfileTest, AppDSN: tdb.DSN(), PoolMax: 8, ConnectTimeout: 5 * time.Second}, clock.System())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	r := &rig{h: h, tdb: tdb, ws: id(tag + "ws"), t1: id(tag + "t1"), t2: id(tag + "t2"), tp: id(tag + "tp"), p1: id(tag + "p1"), p2: id(tag + "p2"), member: id(tag + "u"), itype: id(tag + "it"), level: id(tag + "sl"), tag: tag, store: releases.PgStore{Ring: ringOf(t, keyA)}}
	actor := reqctx.Actor{WorkspaceID: r.ws, MemberType: "internal", ActorType: "system"}
	r.ctx = clock.WithContext(reqctx.WithActor(bg, actor), clock.Fake(time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)))
	rep := strings.NewReplacer(":WS:", r.ws.String(), ":T1:", r.t1.String(), ":T2:", r.t2.String(), ":TP:", r.tp.String(), ":P1:", r.p1.String(), ":P2:", r.p2.String(), ":IT:", id(tag+"it").String(), ":U:", r.member.String(), ":R:", id(tag+"role").String(), ":SL:", r.level.String(), ":WF:", id(tag+"wf").String(), ":ST1:", id(tag+"st1").String(), ":ST2:", id(tag+"st2").String(), ":ST3:", id(tag+"st3").String())
	tdb.OwnerExec(t, rep.Replace(seedTmpl))
	return r
}

func (r *rig) tx(t *testing.T, fn func(ctx context.Context, q db.Tx) error) {
	t.Helper()
	if err := r.h.WithTx(r.ctx, db.TxOptions{Workspace: r.ws}, func(ctx context.Context, tx db.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
}

// add inserts a version through the store; sort keys follow the call order.
func (r *rig) add(t *testing.T, name string, scope releases.ScopeType, team, proj *uuid.UUID) releases.Version {
	t.Helper()
	var v releases.Version
	r.tx(t, func(ctx context.Context, tx db.Tx) (err error) {
		key, err := r.store.SortKeyBefore(ctx, tx, r.ws, nil)
		if err != nil {
			return err
		}
		v, err = r.store.Insert(ctx, tx, releases.NewVersion{ID: id(name + string(scope)), WorkspaceID: r.ws, ScopeType: scope, TeamID: team, ProjectID: proj, Name: name, SortKey: key})
		return err
	})
	return v
}

// allVisible composes the viewer predicate of a member who sees every unrestricted issue: workspace, live, no security level.
type allVisible struct{ ws uuid.UUID }

type wsPred struct{ ws uuid.UUID }

func (p wsPred) Write(b *sqlb.Builder) string {
	return "i.workspace_id = " + b.Arg(p.ws) + " AND i.deleted_at IS NULL AND i.security_level_id IS NULL"
}

func (a allVisible) Compose(context.Context, db.Querier, visibility.Request) (visibility.Composed, error) {
	return visibility.Composed{Where: wsPred{a.ws}}, nil
}

var issueSeq int

// issue inserts one issue and returns its id; sortKey orders the scope listing, status is the category.
func (r *rig) issue(t *testing.T, tag string, team uuid.UUID, proj *uuid.UUID, status, sortKey string) uuid.UUID {
	t.Helper()
	return r.issueWith(t, tag, team, proj, status, sortKey, "NULL")
}

// restricted inserts an issue carrying the security level.
func (r *rig) restricted(t *testing.T, tag string, team uuid.UUID, status, sortKey string) uuid.UUID {
	t.Helper()
	return r.issueWith(t, tag, team, nil, status, sortKey, "'"+r.level.String()+"'")
}

func (r *rig) issueWith(t *testing.T, tag string, team uuid.UUID, proj *uuid.UUID, status, sortKey, level string) uuid.UUID {
	t.Helper()
	issueSeq++
	iid, p := id(fmt.Sprintf("%s-%d", tag, issueSeq)), "NULL"
	if proj != nil {
		p = "'" + proj.String() + "'"
	}
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
ALTER TABLE issues DISABLE TRIGGER issues_security_guard;
INSERT INTO issues (id, workspace_id, team_id, number, issue_type_id, title, status_id, status_category, sort_key, project_id, security_level_id)
VALUES ('%s', '%s', '%s', %d, '%s', 'Issue %s', '%s', '%s', '%s', %s, %s);
ALTER TABLE issues ENABLE TRIGGER issues_security_guard`,
		r.ws, iid, r.ws, team, issueSeq, r.itype, tag, r.statusOf(status), status, sortKey, p, level))
	return iid
}

func (r *rig) link(t *testing.T, issue, version uuid.UUID, kind string) {
	t.Helper()
	r.tdb.OwnerExec(t, fmt.Sprintf(`SELECT set_config('app.workspace_id', '%s', false);
INSERT INTO issue_versions (workspace_id, issue_id, version_id, kind) VALUES ('%s', '%s', '%s', '%s')`, r.ws, r.ws, issue, version, kind))
}

// statusOf maps a category of the seeded workflow to its status id.
func (r *rig) statusOf(category string) uuid.UUID {
	switch category {
	case "completed":
		return id(r.tag + "st3")
	case "started":
		return id(r.tag + "st2")
	}
	return id(r.tag + "st1")
}
