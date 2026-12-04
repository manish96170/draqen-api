package settings

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var (
	parent = uuid.MustParse("00000003-0000-4000-8000-000000000003")
	root   = uuid.MustParse("00000004-0000-4000-8000-000000000004")
	roleA  = uuid.MustParse("00000005-0000-4000-8000-000000000005")
	roleB  = uuid.MustParse("00000006-0000-4000-8000-000000000006")
)

type chainFake struct{ anc []uuid.UUID }

func (c chainFake) Ancestors(context.Context, db.Querier, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return c.anc, nil
}

func resolveWith(t *testing.T, rows []fakeRow, key Key, c Context, anc ...uuid.UUID) Resolved {
	t.Helper()
	q := &fakeQ{rows: map[uuid.UUID][]fakeRow{wsA: rows}}
	e, _ := newEngine(t, mustReg(t, ex), func(d *Deps) { d.Teams = chainFake{anc} })
	r, err := e.Resolve(ctxFor(wsA, q, false), q, wsA, key, c)
	must(t, err)
	return r
}

func fr(scope string, id uuid.UUID, key Key, v string, locked bool) fakeRow {
	return fakeRow{scope: scope, id: id, key: key, value: v, locked: locked}
}

// RULE-18, 03 4.3: default, then workspace, role, team ancestors, user; value, source, default and inherited_from.
func TestResolveWalksTheChain(t *testing.T) {
	const k = "shell.layout"
	r := resolveWith(t, nil, k, Context{})
	if r.Source.Scope != ScopeDefault || string(r.Value) != `{"sections":[],"v":1}` && string(r.Value) != `{"v":1,"sections":[]}` || r.Inherited != nil || r.Locked {
		t.Fatalf("default: %+v", r)
	}
	rows := []fakeRow{fr(ScopeWorkspace, wsA, k, `{"w":1}`, false), fr(ScopeRole, roleB, k, `{"r":1}`, false), fr(ScopeUser, usr, k, `{"u":1}`, false)}
	r = resolveWith(t, rows, k, Context{UserID: usr, RoleIDs: []uuid.UUID{roleA, roleB}})
	if r.Source != (Source{ScopeUser, usr}) || string(r.Value) != `{"u":1}` || r.Inherited == nil || r.Inherited.From != (Source{ScopeRole, roleB}) || string(r.Inherited.Value) != `{"r":1}` {
		t.Fatalf("user wins over role over workspace: %+v inherited %+v", r, r.Inherited)
	}
	r = resolveWith(t, rows, k, Context{RoleIDs: []uuid.UUID{roleA, roleB}})
	if r.Source.Scope != ScopeRole || r.Inherited.From.Scope != ScopeWorkspace {
		t.Fatalf("role wins without a user: %+v", r)
	}
	r = resolveWith(t, rows, k, Context{})
	if r.Source.Scope != ScopeWorkspace || r.Inherited.From.Scope != ScopeDefault || r.Inherited.Value == nil {
		t.Fatalf("workspace: %+v", r)
	}
}

func TestResolveRoleOrderIsPrecedence(t *testing.T) {
	const k = "shell.layout"
	rows := []fakeRow{fr(ScopeRole, roleA, k, `{"a":1}`, false), fr(ScopeRole, roleB, k, `{"b":1}`, false)}
	if r := resolveWith(t, rows, k, Context{RoleIDs: []uuid.UUID{roleB, roleA}}); r.Source.ID != roleB {
		t.Fatalf("the first role of the list has precedence: %+v", r.Source)
	}
}

// An upper lock stops the walk: lower rows are ignored, locked_at names the lock, the row stays when the lock goes.
func TestResolveLockStopsTheWalk(t *testing.T) {
	const k = "csat.enabled"
	rows := []fakeRow{fr(ScopeWorkspace, wsA, k, `true`, true), fr(ScopeTeam, team, k, `false`, false)}
	r := resolveWith(t, rows, k, Context{TeamID: team})
	if string(r.Value) != "true" || !r.Locked || r.LockedAt == nil || *r.LockedAt != (Source{ScopeWorkspace, wsA}) || r.Source.Scope != ScopeWorkspace {
		t.Fatalf("lock must stop the walk: %+v", r)
	}
	rows[0].locked = false
	if r = resolveWith(t, rows, k, Context{TeamID: team}); string(r.Value) != "false" || r.Locked || r.LockedAt != nil {
		t.Fatalf("unlocked: the lower row reappears: %+v", r)
	}
}

func TestResolveNonLockableIgnoresLock(t *testing.T) {
	const k = "team.inherit.workflow"
	rows := []fakeRow{fr(ScopeTeam, team, k, `false`, true)}
	if r := resolveWith(t, rows, k, Context{TeamID: team}); r.Locked || r.LockedAt != nil {
		t.Fatalf("not lockable: %+v", r)
	}
}

// inherit_group: a team inherits its ancestors only while its own team.inherit.<group> row (default true) says so; a key without a group is not inherited.
func TestResolveSubTeamInheritance(t *testing.T) {
	const k = "workflow.transition_mode"
	rows := []fakeRow{fr(ScopeTeam, root, k, `"strict"`, false), fr(ScopeTeam, parent, k, `"free"`, false)}
	if r := resolveWith(t, rows, k, Context{TeamID: team}, root, parent); r.Source.ID != parent || string(r.Value) != `"free"` {
		t.Fatalf("nearest ancestor wins by default: %+v", r)
	}
	off := append(rows, fr(ScopeTeam, team, "team.inherit.workflow", `false`, false))
	if r := resolveWith(t, off, k, Context{TeamID: team}, root, parent); r.Source.Scope != ScopeDefault {
		t.Fatalf("toggle off must cut the ancestors: %+v", r)
	}
	cut := append(rows, fr(ScopeTeam, parent, "team.inherit.workflow", `false`, false))
	if r := resolveWith(t, cut, k, Context{TeamID: team}, root, parent); r.Source.ID != parent {
		t.Fatalf("a parent that does not inherit hides the root only: %+v", r)
	}
	g := []fakeRow{fr(ScopeTeam, parent, "service_desk.show_assignee_to_customers", `"names"`, false)}
	if r := resolveWith(t, g, "service_desk.show_assignee_to_customers", Context{TeamID: team}, parent); r.Source.Scope != ScopeDefault {
		t.Fatalf("no inherit_group: the parent is not read: %+v", r)
	}
}

func TestResolveClampsToInstanceMax(t *testing.T) {
	const k = "files.max_upload_bytes"
	r := resolveWith(t, []fakeRow{fr(ScopeWorkspace, wsA, k, `20000000`, false)}, k, Context{})
	if string(r.Value) != "9437184" || r.Source.Scope != ScopeWorkspace {
		t.Fatalf("a stored value above the instance cap is clamped: %+v", r)
	}
	if r = resolveWith(t, nil, k, Context{}); string(r.Value) != "9437184" || string(r.Default) != "10485760" {
		t.Fatalf("the default is clamped too, Default stays the code default: %+v", r)
	}
}

func TestResolveIgnoresScopesTheKeyDoesNotAllow(t *testing.T) {
	const k = "comments.allow_threads"
	rows := []fakeRow{fr(ScopeUser, usr, k, `false`, false), fr(ScopeRole, roleA, k, `false`, false)}
	if r := resolveWith(t, rows, k, Context{UserID: usr, RoleIDs: []uuid.UUID{roleA}}); string(r.Value) != "true" {
		t.Fatalf("role and user rows of a workspace/team key must not count: %+v", r)
	}
}
