package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

func move(from, to uuid.UUID, u uuid.UUID) engine.ChangeInput {
	return engine.ChangeInput{TeamID: team, IssueTypeID: typ, IssueID: id("issue"), FromStatusID: ptr(from), ToStatusID: to, Actor: actor(u), Via: "ui"}
}

// F06-RULE-8, RULE-9, RULE-10: mode, edge pick and ACL denial through CheckChange.
func TestCheckChangeEdges(t *testing.T) {
	cases := []struct {
		name   string
		mode   string
		edges  []*engine.Edge
		in     engine.ChangeInput
		want   string
		gates  int
		tid    string
		allows bool
	}{
		{"RULE-8 strict no edge", "strict", nil, move(stA, stB, userDev), engine.DenyTransitionNotAllowed, 0, "", false},
		{"RULE-8 strict exact edge", "strict", []*engine.Edge{edge("e1", ptr(stA), stB, false)}, move(stA, stB, userDev), "", 1, "e1", true},
		{"RULE-8 strict wildcard edge", "strict", []*engine.Edge{edge("w1", nil, stB, false)}, move(stA, stB, userDev), "", 1, "w1", true},
		{"RULE-8 free no edge", "free", nil, move(stA, stB, userDev), "", 1, "", true},
		{"RULE-8 strict edge other direction", "strict", []*engine.Edge{edge("e1", ptr(stB), stA, false)}, move(stA, stB, userDev), engine.DenyTransitionNotAllowed, 0, "", false},
		{"RULE-9 restricted exact wins over open wildcard", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true, allow("role", roleQA)), edge("w1", nil, stB, false)}, move(stA, stB, userDev), engine.DenyTransitionACL, 0, "e1", false},
		{"RULE-9 restricted exact allows holder", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true, allow("role", roleQA))}, move(stA, stB, userQA), "", 1, "e1", true},
		{"RULE-9 open exact, restricted wildcard applies", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, false), edge("w1", nil, stB, true, allow("role", roleQA))}, move(stA, stB, userDev), engine.DenyTransitionACL, 0, "w1", false},
		{"RULE-9 deny beats allow", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true, allow("role", roleQA), deny("group", grp))}, move(stA, stB, userQA), engine.DenyTransitionACL, 0, "e1", false},
		{"RULE-9 deny on an open edge", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, false, deny("role", roleDev))}, move(stA, stB, userDev), engine.DenyTransitionACL, 0, "e1", false},
		{"RULE-9 allow by member type", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true, engine.Subject{Kind: "member_type", MemberType: "internal", Effect: "allow"})}, move(stA, stB, userDev), "", 1, "e1", true},
		{"RULE-9 allow by group", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true, allow("group", grp))}, move(stA, stB, userQA), "", 1, "e1", true},
		{"RULE-11 runtime: restricted without allow denies everyone", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true)}, move(stA, stB, userQA), engine.DenyTransitionACL, 0, "e1", false},
		{"RULE-10 acl denial carries no gate run", "free",
			[]*engine.Edge{edge("e1", ptr(stA), stB, true, allow("role", roleQA))}, withOverride(move(stA, stB, userDev)), engine.DenyTransitionACL, 0, "e1", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, c.mode, c.edges...)
			d, err := r.svc.CheckChange(context.Background(), r.q, c.in)
			if err != nil {
				t.Fatal(err)
			}
			if d.DenyReason != c.want || d.Allowed != c.allows || r.gates.calls != c.gates {
				t.Fatalf("deny=%q allowed=%v gates=%d, want %q %v %d", d.DenyReason, d.Allowed, r.gates.calls, c.want, c.allows, c.gates)
			}
			if c.tid != "" && (d.TransitionID == nil || *d.TransitionID != id(c.tid)) {
				t.Fatalf("transition id %v, want %s", d.TransitionID, c.tid)
			}
		})
	}
}

func withOverride(in engine.ChangeInput) engine.ChangeInput {
	in.Override = &gates.Override{Reason: "because"}
	return in
}

// F06-RULE-28: a type without an enabled binding is refused before any status or gate work.
func TestTypeNotEnabled(t *testing.T) {
	r := newRig(t, "free")
	r.repo.bind = engine.Binding{WorkflowID: wf, Enabled: false}
	in := engine.ChangeInput{Create: true, TeamID: team, IssueTypeID: typ, ToStatusID: stA, Actor: actor(userDev), Via: "ui"}
	d, err := r.svc.CheckChange(context.Background(), r.q, in)
	if err != nil || d.Allowed || d.DenyReason != engine.DenyNotEnabledInTeam || r.gates.calls != 0 || len(r.repo.lockSeq) != 0 {
		t.Fatalf("decision %+v err %v gates %d locks %d", d, err, r.gates.calls, len(r.repo.lockSeq))
	}
	if _, err = r.svc.ResolveWorkflow(ctxWS(), r.q, team, typ); !errors.Is(err, engine.ErrTypeNotEnabled) {
		t.Fatalf("ResolveWorkflow: %v", err)
	}
	r.repo.bind = engine.Binding{}
	if _, err = r.svc.ResolveWorkflow(ctxWS(), r.q, id("other"), typ); !errors.Is(err, engine.ErrTypeNotEnabled) {
		t.Fatalf("missing row: %v", err)
	}
}

func ctxWS() context.Context { return reqctx.WithActor(context.Background(), actor(userDev)) }

// DEC-2: the target status is locked FOR KEY SHARE before the verdict; a missing, soft-deleted or foreign-workflow status is status_not_in_workflow.
func TestStatusLockAndMembership(t *testing.T) {
	r := newRig(t, "free")
	other := id("foreign")
	r.repo.locked[other] = id("otherwf")
	for _, c := range []struct {
		name string
		to   uuid.UUID
		want string
	}{{"live status", stB, ""}, {"soft deleted or missing", id("gone"), engine.DenyStatusNotInWorkflow}, {"other workflow", other, engine.DenyStatusNotInWorkflow}} {
		r.repo.lockSeq = nil
		d, err := r.svc.CheckChange(context.Background(), r.q, move(stA, c.to, userDev))
		if err != nil || d.DenyReason != c.want {
			t.Fatalf("%s: %+v %v", c.name, d, err)
		}
		if len(r.repo.lockSeq) != 1 || r.repo.lockSeq[0] != c.to {
			t.Fatalf("%s: lock sequence %v", c.name, r.repo.lockSeq)
		}
	}
}

// RULE-13: the engine holds no authorizer; it never grants. An actor that fails the edge ACL is denied however the gates would answer.
func TestEngineNeverGrants(t *testing.T) {
	r := newRig(t, "free", edge("e1", ptr(stA), stB, true, allow("role", roleQA)))
	r.gates.out = &gates.Outcome{CanOverride: true}
	d, _ := r.svc.CheckChange(context.Background(), r.q, move(stA, stB, userDev))
	if d.Allowed || d.DenyReason != engine.DenyTransitionACL {
		t.Fatalf("%+v", d)
	}
}
