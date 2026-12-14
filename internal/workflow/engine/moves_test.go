package engine_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

func movesOf(t *testing.T, r *rig, from *uuid.UUID, u uuid.UUID) map[uuid.UUID]engine.Move {
	t.Helper()
	ms, err := r.svc.AllowedMoves(context.Background(), r.q, engine.MovesInput{TeamID: team, IssueTypeID: typ, FromStatusID: from, Actor: actor(u)})
	if err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]engine.Move{}
	for _, m := range ms {
		out[m.ToStatusID] = m
	}
	return out
}

// F06-RULE-14: all live statuses but the current one, flagged; strict marks edgeless targets, ACL marks restricted ones.
func TestAllowedMoves(t *testing.T) {
	r := newRig(t, "strict", edge("e1", ptr(stA), stB, false), edge("e2", nil, stC, true, allow("role", roleQA)))
	m := movesOf(t, r, ptr(stA), userDev)
	if len(m) != 2 || m[stA].ToStatusID != uuid.Nil {
		t.Fatalf("moves %v", m)
	}
	if !m[stB].Allowed || m[stB].TransitionID == nil || *m[stB].TransitionID != id("e1") {
		t.Fatalf("B %+v", m[stB])
	}
	if m[stC].Allowed || m[stC].Reason != engine.DenyTransitionACL || !m[stC].Restricted {
		t.Fatalf("C for dev %+v", m[stC])
	}
	if c := movesOf(t, r, ptr(stA), userQA)[stC]; !c.Allowed {
		t.Fatalf("C for qa %+v", c)
	}
	if b := movesOf(t, r, ptr(stC), userQA)[stB]; b.Allowed || b.Reason != engine.DenyTransitionNotAllowed {
		t.Fatalf("B from C in strict %+v", b)
	}
}

func TestAllowedMovesFreeAndCreate(t *testing.T) {
	r := newRig(t, "free")
	if m := movesOf(t, r, ptr(stA), userDev); len(m) != 2 || !m[stB].Allowed || !m[stC].Allowed {
		t.Fatalf("free %v", m)
	}
	if m := movesOf(t, r, nil, userDev); len(m) != 3 || !m[stA].Allowed {
		t.Fatalf("create picker %v", m)
	}
}

// RULE-14: hidden statuses are omitted from the moves and from HiddenStatusIDs for matching subjects only.
func TestHiddenStatuses(t *testing.T) {
	r := newRig(t, "free")
	r.repo.hidden = []engine.HiddenRow{
		{StatusID: stB, Subject: engine.Subject{Kind: "role", ID: roleDev}},
		{StatusID: stC, Subject: engine.Subject{Kind: "member_type", MemberType: "customer"}},
	}
	if m := movesOf(t, r, ptr(stA), userDev); len(m) != 1 || m[stC].ToStatusID != stC {
		t.Fatalf("dev sees %v", m)
	}
	h, err := r.svc.HiddenStatusIDs(context.Background(), r.q, actor(userQA), team)
	if err != nil || len(h) != 0 {
		t.Fatalf("qa %v %v", h, err)
	}
	h, _ = r.svc.HiddenStatusIDs(context.Background(), r.q, actor(userDev), team)
	if _, ok := h[stB]; !ok || len(h) != 1 {
		t.Fatalf("dev %v", h)
	}
	cust := actor(id("cust"))
	cust.MemberType = "customer"
	h, _ = r.svc.HiddenStatusIDs(context.Background(), r.q, cust, team)
	if _, ok := h[stC]; !ok {
		t.Fatalf("customer by member type of the actor: %v", h)
	}
}

func TestInitialStatus(t *testing.T) {
	r := newRig(t, "free")
	ref, err := r.svc.ResolveWorkflow(ctxWS(), r.q, team, typ)
	if err != nil || ref.WorkflowID != wf {
		t.Fatalf("%+v %v", ref, err)
	}
	st, err := r.svc.InitialStatus(ctxWS(), r.q, ref)
	if err != nil || st.ID != stA || st.Category != "unstarted" {
		t.Fatalf("%+v %v", st, err)
	}
}

func movesIn(from uuid.UUID) engine.MovesInput {
	return engine.MovesInput{TeamID: team, IssueTypeID: typ, FromStatusID: ptr(from), Actor: actor(userDev)}
}
