//go:build dbtest

package engine_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

var stLabels = [3]string{"s0", "s1", "s2"}

func (r *dbRig) buildCase(t *testing.T, c acltest.Case) {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("DELETE FROM status_visibility; DELETE FROM workflow_transitions; DELETE FROM role_assignments;\n")
	for i, e := range c.Edges {
		from := "NULL"
		if e.From >= 0 {
			from = "':" + strings.ToUpper(stLabels[e.From]) + ":'"
		}
		mode := map[bool]string{true: "restricted", false: "everyone"}[e.Restricted]
		eid := lit(fmt.Sprintf("edge%d", i))
		fmt.Fprintf(&sb, "INSERT INTO workflow_transitions (id, workspace_id, workflow_id, from_status_id, to_status_id, access_mode, sort_key) VALUES ('%s', ':WS:', ':WF:', %s, ':%s:', '%s', 'k%d');\n",
			eid, from, strings.ToUpper(stLabels[e.To]), mode, i)
		for j, s := range e.Subjects {
			col, val := map[string]string{"role": "role_id", "group": "group_id", "member_type": "member_type"}[s.Kind], "'"+lit(s.Ref)+"'"
			if s.Kind == "member_type" {
				val = "'" + s.Ref + "'"
			}
			fmt.Fprintf(&sb, "INSERT INTO workflow_transition_acl (id, workspace_id, transition_id, subject_type, %s, effect) VALUES ('%s', ':WS:', '%s', '%s', %s, '%s');\n",
				col, lit(fmt.Sprintf("acl%d_%d", i, j)), eid, s.Kind, val, s.Effect)
		}
	}
	for _, role := range c.Inherited {
		fmt.Fprintf(&sb, "INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, scope_id) VALUES (gen_random_uuid(), ':WS:', 'user', '%s', 'internal', '%s', 'team', ':TP:');\n", lit(c.User), lit(role))
	}
	for _, role := range c.Decoys {
		u, rl := lit(c.User), lit(role)
		fmt.Fprintf(&sb, `INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, scope_id) VALUES (gen_random_uuid(), ':WS:', 'user', '%[1]s', 'internal', '%[2]s', 'team', ':T2:');
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, revoked_at) VALUES (gen_random_uuid(), ':WS:', 'user', '%[1]s', 'internal', '%[2]s', 'workspace', now());
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, expires_at) VALUES (gen_random_uuid(), ':WS:', 'user', '%[1]s', 'internal', '%[2]s', 'workspace', now() - interval '1 day');
`, u, rl)
	}
	r.exec(t, sb.String())
}

func pgInstance(r *dbRig, svc *engine.Service, user string) acltest.Instance {
	a := r.actor(user)
	return acltest.Instance{Reader: svc, Within: r.within(true), Actor: a, Team: acltest.ID("team1"), Workflow: acltest.ID("wf"),
		Statuses: [3]uuid.UUID{acltest.ID("s0"), acltest.ID("s1"), acltest.ID("s2")},
		Hidden: func(ctx context.Context, q db.Querier) (map[uuid.UUID]struct{}, error) {
			return svc.HiddenStatusIDs(ctx, q, a, acltest.ID("team1"))
		}}
}

// inherit is switched per case (the stub of the team.inherit.access setting).
func pgService(t *testing.T, inherit *bool) *engine.Service {
	hold, err := engine.NewPgHoldings(func(context.Context, db.Querier, uuid.UUID, uuid.UUID) (bool, error) { return *inherit, nil })
	if err != nil {
		t.Fatal(err)
	}
	svc, err := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fakeMode("free"), Holdings: hold, Gates: &fakeGates{out: &gates.Outcome{}}})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// The contract of acltest against the pgx-backed engine over the real identity and workflow tables (role_assignments with scope, closure,
// revocation and expiry, group_members, workspace_members, workflow_transition_acl). This is the AclReader contract test with 01.
func TestAclReaderContractPg(t *testing.T) {
	r := newDBRig(t)
	inherit := true
	svc := pgService(t, &inherit)
	acltest.Run(t, func(t *testing.T, c acltest.Case) acltest.Instance {
		r.buildCase(t, c)
		inherit = !c.NoInherit
		svc.Invalidate(acltest.ID("ws"))
		return pgInstance(r, svc, c.User)
	})
}

func TestHiddenContractPg(t *testing.T) {
	r := newDBRig(t)
	inherit := true
	svc := pgService(t, &inherit)
	acltest.RunHidden(t, func(t *testing.T, c acltest.HiddenCase) acltest.Instance {
		r.buildCase(t, acltest.Case{User: c.User, Inherited: c.Inherited})
		var sb strings.Builder
		for i, h := range c.Rows {
			col, val := map[string]string{"role": "role_id", "group": "group_id", "member_type": "member_type"}[h.Subject.Kind], "'"+lit(h.Subject.Ref)+"'"
			if h.Subject.Kind == "member_type" {
				val = "'" + h.Subject.Ref + "'"
			}
			fmt.Fprintf(&sb, "INSERT INTO status_visibility (id, workspace_id, team_id, status_id, subject_type, %s) VALUES ('%s', ':WS:', ':T1:', ':%s:', '%s', %s);\n",
				col, lit(fmt.Sprintf("vis%d", i)), "S"+fmt.Sprint(h.Status), h.Subject.Kind, val)
		}
		if sb.Len() > 0 {
			r.exec(t, sb.String())
		}
		inherit = !c.NoInherit
		svc.Invalidate(acltest.ID("ws"))
		return pgInstance(r, svc, c.User)
	})
}
