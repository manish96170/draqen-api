//go:build dbtest

package engine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

var (
	dws, dteam, dwf = acltest.ID("ws"), acltest.ID("team1"), acltest.ID("wf")
	dS              = [3]uuid.UUID{acltest.ID("s0"), acltest.ID("s1"), acltest.ID("s2")}
)

func (r *dbRig) read(t *testing.T, fn func(ctx context.Context, q db.Querier)) {
	t.Helper()
	if err := r.within(true)(func(ctx context.Context, q db.Querier) error { fn(ctx, q); return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestPgRepoReads(t *testing.T) {
	r := newDBRig(t)
	r.exec(t, `INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, access_mode, sort_key, is_enabled) VALUES
  ('`+lit("e1")+`', ':WS:', ':WF:', ':S0:', ':S1:', 'restricted', 'a', true), ('`+lit("e2")+`', ':WS:', ':WF:', NULL, ':S2:', 'everyone', 'b', true),
  ('`+lit("e3")+`', ':WS:', ':WF:', ':S1:', ':S2:', 'everyone', 'c', false);
INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id, effect) VALUES (gen_random_uuid(), ':WS:', '`+lit("e1")+`', 'role', ':RQA:', 'allow');
INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, member_type, effect) VALUES (gen_random_uuid(), ':WS:', '`+lit("e1")+`', 'member_type', 'customer', 'deny');
INSERT INTO status_visibility (id, workspace_id, team_id, status_id, subject_type, member_type) VALUES (gen_random_uuid(), ':WS:', ':T1:', ':S2:', 'member_type', 'customer');
UPDATE config_epochs SET workflow_epoch = 7;`)
	r.read(t, func(ctx context.Context, q db.Querier) {
		repo := engine.PgRepo{}
		if n, err := repo.Workflow(ctx, q, dws); err != nil || n != 7 {
			t.Errorf("epoch %d %v", n, err)
		}
		if n, err := repo.Workflow(ctx, q, uuid.New()); err != nil || n != 0 {
			t.Errorf("unknown workspace epoch %d %v", n, err)
		}
		b, err := repo.Binding(ctx, q, dws, dteam, acltest.ID("type"))
		if err != nil || !b.Enabled || b.WorkflowID != dwf {
			t.Errorf("binding %+v %v", b, err)
		}
		if b, _ = repo.Binding(ctx, q, dws, acltest.ID("team2"), acltest.ID("type")); b.Enabled {
			t.Errorf("unbound team: %+v", b)
		}
		snap, err := repo.Load(ctx, q, dws, dwf)
		if err != nil || len(snap.Statuses) != 3 || snap.Default().ID != dS[0] || snap.Statuses[2].ID != dS[2] {
			t.Fatalf("statuses %+v %v", snap, err)
		}
		e1 := snap.Exact(dS[0], dS[1])
		if e1 == nil || !e1.Restricted || len(e1.Subjects) != 2 || e1.ID != acltest.ID("e1") {
			t.Errorf("e1 %+v", e1)
		}
		if w := snap.Wildcard(dS[2]); w == nil || w.From != nil || w.Restricted {
			t.Errorf("wildcard %+v", w)
		}
		if snap.Exact(dS[1], dS[2]) != nil {
			t.Error("a disabled edge must not load (RULE-9)")
		}
		if _, err = repo.Load(ctx, q, dws, uuid.New()); err == nil {
			t.Error("an unknown workflow is an error")
		}
		rows, err := repo.Visibility(ctx, q, dws, dteam)
		if err != nil || len(rows) != 1 || rows[0].StatusID != dS[2] || rows[0].Subject.MemberType != "customer" {
			t.Errorf("visibility %+v %v", rows, err)
		}
	})
}

func TestPgHoldingsAndTenantIsolation(t *testing.T) {
	r := newDBRig(t)
	r.exec(t, `INSERT INTO role_assignments (id, workspace_id, subject_type, group_id, subject_member_type, role_id, scope_type, scope_id) VALUES
  (gen_random_uuid(), ':WS:', 'group', ':GOPS:', 'internal', ':RDEV:', 'team', ':T1:');`)
	r.read(t, func(ctx context.Context, q db.Querier) {
		h, err := engine.PgHoldings{}.Holdings(ctx, q, dws, acltest.ID(acltest.UserQA), dteam)
		if err != nil || h.MemberType != "internal" || !h.Roles[acltest.ID(acltest.RoleQA)] || !h.Roles[acltest.ID(acltest.RoleDev)] || !h.Groups[acltest.ID(acltest.GroupOps)] {
			t.Errorf("qa: %+v %v (base role, role through the group at team scope, group)", h, err)
		}
		other, _ := engine.PgHoldings{}.Holdings(ctx, q, dws, acltest.ID(acltest.UserQA), acltest.ID("team2"))
		if other.Roles[acltest.ID(acltest.RoleDev)] {
			t.Error("a role assigned at the scope of team one must not count in team two")
		}
		gone, _ := engine.PgHoldings{}.Holdings(ctx, q, dws, acltest.ID(acltest.UserGone), dteam)
		if gone.MemberType != "" || len(gone.Roles) != 0 {
			t.Errorf("a suspended member holds nothing: %+v", gone)
		}
		foreign, _ := engine.PgHoldings{}.Holdings(ctx, q, uuid.New(), acltest.ID(acltest.UserQA), dteam)
		if foreign.MemberType != "" {
			t.Errorf("another workspace id reads nothing under RLS: %+v", foreign)
		}
	})
}

// CheckChange end to end over real tables with the real gate evaluator: strict mode, ACL, the FOR KEY SHARE lock and RULE-28.
func TestCheckChangePg(t *testing.T) {
	r := newDBRig(t)
	r.exec(t, `INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, access_mode, sort_key) VALUES
  ('`+lit("e1")+`', ':WS:', ':WF:', ':S0:', ':S1:', 'restricted', 'a'), ('`+lit("e2")+`', ':WS:', ':WF:', NULL, ':S2:', 'everyone', 'b');
INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, role_id, effect) VALUES (gen_random_uuid(), ':WS:', '`+lit("e1")+`', 'role', ':RQA:', 'allow');`)
	reg := gates.Launch(gates.Deps{})
	ev, err := gates.NewEvaluator(reg, gates.PgLoader{}, nopMatcher{}, nopPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fakeMode("strict"), Holdings: engine.PgHoldings{}, Gates: ev})
	if err != nil {
		t.Fatal(err)
	}
	check := func(user string, from, to int, typ uuid.UUID) *engine.ChangeDecision {
		var d *engine.ChangeDecision
		err := r.h.WithTx(reqctxFor(r, user), db.TxOptions{Workspace: dws}, func(ctx context.Context, tx db.Tx) error {
			var e error
			d, e = svc.CheckChange(ctx, tx, engine.ChangeInput{TeamID: dteam, IssueTypeID: typ, IssueID: uuid.New(), FromStatusID: &dS[from], ToStatusID: dS[to], Actor: r.actor(user), Via: "ui"})
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	ty := acltest.ID("type")
	if d := check(acltest.UserQA, 0, 1, ty); !d.Allowed || d.TransitionID == nil || *d.TransitionID != acltest.ID("e1") {
		t.Errorf("qa A->B %+v", d)
	}
	if d := check(acltest.UserDev, 0, 1, ty); d.DenyReason != engine.DenyTransitionACL {
		t.Errorf("dev A->B %+v", d)
	}
	if d := check(acltest.UserDev, 0, 2, ty); !d.Allowed {
		t.Errorf("wildcard A->C %+v", d)
	}
	if d := check(acltest.UserDev, 1, 0, ty); d.DenyReason != engine.DenyTransitionNotAllowed {
		t.Errorf("strict without edge %+v", d)
	}
	if d := check(acltest.UserDev, 0, 1, acltest.ID("other-type")); d.DenyReason != engine.DenyNotEnabledInTeam {
		t.Errorf("RULE-28 %+v", d)
	}
}
