package engine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// A gate failure is a decision, not an error; the evaluator gets the change with the workflow and the proposed state.
func TestCheckChangeComposesGates(t *testing.T) {
	r := newRig(t, "free", edge("e1", ptr(stA), stB, false))
	fail := gates.GateFailure{GateID: id("g1"), GateType: "comment_required", Message: "m", Missing: []gates.Missing{{Field: "comment", Reason: "comment_missing"}}}
	r.gates.out = &gates.Outcome{Failures: []gates.GateFailure{fail}, CanOverride: true}
	in := move(stA, stB, userDev)
	in.After = "after-state"
	d, err := r.svc.CheckChange(context.Background(), r.q, in)
	if err != nil || d.Allowed || len(d.Failures) != 1 || !d.CanOverride || d.DenyReason != "" {
		t.Fatalf("%+v %v", d, err)
	}
	ch := r.gates.last
	if ch.WorkflowID != wf || ch.Workspace != ws || ch.After != "after-state" || ch.To != stB || ch.From == nil || *ch.From != stA || ch.Via != "ui" {
		t.Fatalf("change %+v", ch)
	}
	if d.Err("ui") != nil {
		t.Fatal("an interactive failure is a prompt, not an error")
	}
	if p := engine.ToProblem(d); p == nil || p.Code != "gate_failed" {
		t.Fatalf("problem %+v", p)
	}
}

func TestCheckChangeOverrideAndPass(t *testing.T) {
	r := newRig(t, "free")
	r.gates.out = &gates.Outcome{Overridden: []uuid.UUID{id("g1")}}
	d, _ := r.svc.CheckChange(context.Background(), r.q, withOverride(move(stA, stB, userDev)))
	if !d.Allowed || len(d.Overridden) != 1 || engine.ToProblem(d) != nil {
		t.Fatalf("%+v", d)
	}
}

// RULE-8 for a create: no edge applies, strict or free, and the initial status is judged by the gates of (NULL,to).
func TestCreateSkipsEdges(t *testing.T) {
	r := newRig(t, "strict")
	in := engine.ChangeInput{Create: true, TeamID: team, IssueTypeID: typ, ToStatusID: stA, Actor: actor(userDev), Via: "api"}
	d, err := r.svc.CheckChange(context.Background(), r.q, in)
	if err != nil || !d.Allowed || r.gates.calls != 1 || !r.gates.last.Create || r.gates.last.From != nil {
		t.Fatalf("%+v %v", d, err)
	}
}

// RULE-18 (engine part): a rule actor is judged as its run_as user for the edge ACL; a system actor is judged like any actor (no bypass of map or ACL).
func TestRunAsAndSystemActor(t *testing.T) {
	r := newRig(t, "strict", edge("e1", ptr(stA), stB, true, allow("role", roleQA)))
	in := move(stA, stB, userDev)
	in.Actor = reqctx.Actor{WorkspaceID: ws, ActorType: "rule", ActorID: id("rule"), MemberType: "internal"}
	in.Via, in.RunAs = "rule", userQA
	if d, _ := r.svc.CheckChange(context.Background(), r.q, in); !d.Allowed {
		t.Fatalf("run_as qa should pass: %+v", d)
	}
	in.RunAs = userDev
	if d, _ := r.svc.CheckChange(context.Background(), r.q, in); d.DenyReason != engine.DenyTransitionACL {
		t.Fatalf("run_as dev should be denied: %+v", d)
	}
}

func systemMove(from, to uuid.UUID) engine.ChangeInput {
	in := move(from, to, uuid.Nil)
	in.Actor = reqctx.Actor{WorkspaceID: ws, ActorType: "system", MemberType: "internal"}
	in.Via = "system"
	return in
}

// A system actor has no holdings: blocked on a missing strict edge and on a restricted edge, allowed on an open one (RULE-8, 9, 13).
func TestSystemActorIsNotPrivileged(t *testing.T) {
	r := newRig(t, "strict", edge("e1", ptr(stA), stB, true, allow("role", roleQA)), edge("e2", ptr(stA), stC, false))
	cases := []struct {
		name string
		in   engine.ChangeInput
		want string
	}{
		{"missing strict edge", systemMove(stB, stA), engine.DenyTransitionNotAllowed},
		{"restricted ACL edge", systemMove(stA, stB), engine.DenyTransitionACL},
		{"open edge", systemMove(stA, stC), ""},
	}
	for _, c := range cases {
		d, err := r.svc.CheckChange(context.Background(), r.q, c.in)
		if err != nil || d.DenyReason != c.want || d.Allowed != (c.want == "") {
			t.Errorf("%s: %+v %v", c.name, d, err)
		}
	}
	ok, err := r.svc.TransitionAllowed(context.Background(), r.q, systemMove(stA, stB).Actor, team, wf, ptr(stA), stB)
	if err != nil || ok {
		t.Errorf("AclReader for a system actor on a restricted edge: %v %v", ok, err)
	}
}

func TestSameStatusIsNoTransition(t *testing.T) {
	r := newRig(t, "strict")
	d, err := r.svc.CheckChange(context.Background(), r.q, move(stB, stB, userDev))
	if err != nil || !d.Allowed || r.gates.calls != 0 {
		t.Fatalf("%+v %v", d, err)
	}
}
