package authz_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func explainCtx(caller reqctx.Actor) context.Context {
	return reqctx.WithActor(txCtx(caller.UserID, epA), caller)
}

func TestExplainPayloadGolden(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	ex, err := e.Explain(explainCtx(act), act, "issue.delete", authz.Scope{TeamID: tm1})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.MarshalIndent(ex, "", "  ")
	want, err := os.ReadFile("testdata/explain_deny.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got)+"\n" != string(want) {
		t.Fatalf("explain payload drifted:\n%s", got)
	}
}

func TestExplainAllowShowsMatchedGrant(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	ex, err := e.Explain(explainCtx(act), act, "issue.update", authz.Scope{})
	if err != nil || !ex.Decision.Allow || ex.Atom != "issue.update" || len(ex.Decision.Matched) != 1 ||
		ex.Decision.Matched[0].RoleID != rDev || ex.Decision.Matched[0].Source != "base" {
		t.Fatalf("%+v %v", ex, err)
	}
	if want := []string{"1.gate", "2.entitlement", "3.ceiling", "5.credential", "6.collect", "7.scope_match", "9.allow"}; !slices.Equal(ex.Steps, want) {
		t.Fatalf("steps %v", ex.Steps)
	}
}

func TestExplainNeedsSelfOrAnyAtom(t *testing.T) {
	w, act := devWorld()
	e := newEngine(t, w, clock.Fake(t0), nil)
	if _, err := e.Explain(txCtx(user, epA), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrExplainForbidden) {
		t.Fatalf("no caller in ctx: %v", err)
	}
	viewer := actorSnap(user, rView, "internal")
	w.actors[user] = viewer
	if _, err := e.Explain(explainCtx(act), act, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrExplainForbidden) {
		t.Fatalf("caller without authz.explain.self: %v", err)
	}
	w.actors[user] = actorSnap(user, rDev, "internal")
	e.InvalidateActor(wsID, user)
	other := act
	other.UserID = id(801)
	if _, err := e.Explain(explainCtx(act), other, "issue.read", authz.Scope{}); !errors.Is(err, authz.ErrExplainForbidden) {
		t.Fatalf("explaining another member needs authz.explain.any: %v", err)
	}
	w.actors[user] = actorSnap(user, rAdmin, "internal")
	e.InvalidateActor(wsID, user)
	w.epochs[id(801)] = epA
	if ex, err := e.Explain(explainCtx(act), other, "issue.read", authz.Scope{}); err != nil || !ex.Decision.Allow {
		t.Fatalf("%+v %v", ex, err)
	}
}

func TestStepsOfEveryDecisionAreInTheClosedList(t *testing.T) {
	for _, p := range append(personas(), personas2()...) {
		w, act, res, _ := buildCase(p)
		e := newEngine(t, w, clock.Fake(t0), nil)
		act2 := act
		for _, atom := range columns {
			ex, err := e.Explain(reqctx.WithActor(txCtx(user, epA), reqctx.Actor{WorkspaceID: wsID, ActorType: "system", MemberType: "internal"}),
				act2, atom, res)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range ex.Steps {
				if !slices.Contains(authz.Steps, s) {
					t.Errorf("%s: step %q is not in the closed list", p.name, s)
				}
			}
		}
	}
}
