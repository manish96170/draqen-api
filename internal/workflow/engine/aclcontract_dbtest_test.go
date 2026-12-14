//go:build dbtest

package engine_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/engine/acltest"
)

var stLabels = [3]string{"s0", "s1", "s2"}

func (r *dbRig) buildCase(t *testing.T, c acltest.Case) {
	t.Helper()
	var sb strings.Builder
	sb.WriteString("DELETE FROM workflow_transitions; DELETE FROM role_assignments;\n")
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
	for _, role := range c.Decoys {
		u, rl := lit(c.User), lit(role)
		fmt.Fprintf(&sb, `INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, scope_id) VALUES (gen_random_uuid(), ':WS:', 'user', '%[1]s', 'internal', '%[2]s', 'team', ':T2:');
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, revoked_at) VALUES (gen_random_uuid(), ':WS:', 'user', '%[1]s', 'internal', '%[2]s', 'workspace', now());
INSERT INTO role_assignments (id, workspace_id, subject_type, user_id, subject_member_type, role_id, scope_type, expires_at) VALUES (gen_random_uuid(), ':WS:', 'user', '%[1]s', 'internal', '%[2]s', 'workspace', now() - interval '1 day');
`, u, rl)
	}
	r.exec(t, sb.String())
}

// The contract of acltest against the pgx-backed engine over the real identity and workflow tables (role_assignments with scope, revocation and
// expiry, group_members, workspace_members, workflow_transition_acl). This is the AclReader contract test with 01: 01's authz reads the same tables.
func TestAclReaderContractPg(t *testing.T) {
	r := newDBRig(t)
	svc, err := engine.New(engine.Deps{Repo: engine.PgRepo{}, Epochs: engine.PgRepo{}, Mode: fakeMode("free"), Holdings: engine.PgHoldings{}, Gates: &fakeGates{out: &gates.Outcome{}}})
	if err != nil {
		t.Fatal(err)
	}
	acltest.Run(t, func(t *testing.T, c acltest.Case) acltest.Instance {
		r.buildCase(t, c)
		svc.Invalidate(acltest.ID("ws"))
		return acltest.Instance{Reader: svc, Within: r.within(true), Actor: r.actor(c.User), Team: acltest.ID("team1"), Workflow: acltest.ID("wf"),
			Statuses: [3]uuid.UUID{acltest.ID("s0"), acltest.ID("s1"), acltest.ID("s2")}}
	})
}
