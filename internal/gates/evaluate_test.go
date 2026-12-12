package gates_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/gates"
)

var bg = context.Background()

const (
	commentCfg = `{"visibility":"external","min_length":5}`
	prCfg      = `{"min_merged_links":1,"providers":["github"]}`
)

func ids(fs []gates.GateFailure) []uuid.UUID {
	out := make([]uuid.UUID, len(fs))
	for i, f := range fs {
		out[i] = f.GateID
	}
	return out
}

// F06-RULE-15: every applicable gate is evaluated, none short-circuits, failures come back together in position order.
func TestRule15AllGatesEvaluatedNoShortCircuit(t *testing.T) {
	l := fakeLoader{exact: edge(gate("pr", "pr_merged", prCfg, 2), gate("c", "comment_required", commentCfg, 1))}
	s := evaluator(l, fakePolicy{}, gates.Deps{GitLinks: fakeLinks{}})
	out, err := s.Evaluate(bg, nil, change())
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(out.Failures); len(got) != 2 || got[0] != id("c") || got[1] != id("pr") {
		t.Fatalf("failures %v", got)
	}
	if out.Failures[0].Missing[0].Reason != gates.ReasonCommentMissing || out.Failures[1].Missing[0].Reason != gates.ReasonNoMergedPR {
		t.Fatalf("reasons %+v", out.Failures)
	}
}

func TestRule15NoGatesPasses(t *testing.T) {
	out, err := evaluator(fakeLoader{}, fakePolicy{}, gates.Deps{}).Evaluate(bg, nil, change())
	if err != nil || len(out.Failures) != 0 || out.NonInteractive {
		t.Fatalf("%+v %v", out, err)
	}
}

// F06-RULE-22: an unknown gate type fails closed with reason unknown_gate_type; can_override only with the atom.
func TestRule22UnknownTypeFailsClosed(t *testing.T) {
	for name, tc := range map[string]struct{ override bool }{"no atom": {false}, "atom": {true}} {
		t.Run(name, func(t *testing.T) {
			l := fakeLoader{exact: edge(gate("x", "required_fields", `{"fields":[]}`, 0))}
			out, err := evaluator(l, fakePolicy{override: tc.override}, gates.Deps{}).Evaluate(bg, nil, change())
			if err != nil || len(out.Failures) != 1 {
				t.Fatalf("%+v %v", out, err)
			}
			m := out.Failures[0].Missing[0]
			if m.Reason != gates.ReasonUnknownGateType || out.CanOverride != tc.override {
				t.Fatalf("missing %+v can_override %v", m, out.CanOverride)
			}
		})
	}
}

// F06-RULE-26: no server-side pending state: the same change is judged afresh, and the atomic retry with the comment passes.
func TestRule26AtomicRetryHasNoPendingState(t *testing.T) {
	s := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{}, gates.Deps{})
	ch := change()
	for i := 0; i < 2; i++ {
		if out, _ := s.Evaluate(bg, nil, ch); len(out.Failures) != 1 {
			t.Fatalf("attempt %d: %+v", i, out)
		}
	}
	ch.NewComment = &gates.CommentInput{Visibility: "external", PlainText: "we need the logs"}
	if out, err := s.Evaluate(bg, nil, ch); err != nil || len(out.Failures) != 0 {
		t.Fatalf("retry: %+v %v", out, err)
	}
}

// RULE-18: system actors (status deletion plan) bypass gates and are recorded in Bypassed for the audit; a rule actor is judged as run_as.
func TestRule18SystemActorBypassesWithRecord(t *testing.T) {
	s := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{}, gates.Deps{})
	ch := change()
	ch.Actor.ActorType = "system"
	out, err := s.Evaluate(bg, nil, ch)
	if err != nil || len(out.Failures) != 0 || len(out.Bypassed) != 1 || out.Bypassed[0] != id("c") {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestRule18RunAsUserIsJudged(t *testing.T) {
	fc := &fakeComments{}
	s := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", `{"min_length":0,"must_be_new_in_this_change":false}`, 0))}, fakePolicy{}, gates.Deps{Comments: fc})
	ch := change()
	ch.Via, ch.Actor.ActorType, ch.Actor.ActorID, ch.RunAs = "rule", "rule", id("rule"), id("owner")
	if _, err := s.Evaluate(bg, nil, ch); err != nil {
		t.Fatal(err)
	}
	if fc.asked != id("owner") {
		t.Fatalf("recent comment looked up for %v, want the run_as user", fc.asked)
	}
}

// Q10: a rule, git, macro or import change that fails a gate carries the non-interactive verdict; the caller returns Err and writes nothing.
func TestQ10NonInteractiveFailsWithoutOverride(t *testing.T) {
	for _, via := range []string{"rule", "git", "macro", "import"} {
		t.Run(via, func(t *testing.T) {
			s := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{override: true}, gates.Deps{})
			ch := change()
			ch.Via = via
			ch.Override = &gates.Override{Reason: "please"}
			out, err := s.Evaluate(bg, nil, ch)
			if err != nil || !out.NonInteractive || len(out.Failures) != 1 || len(out.Overridden) != 0 || out.CanOverride {
				t.Fatalf("%+v %v", out, err)
			}
			var ni *gates.NonInteractiveError
			if e := out.Err(via); !errors.Is(e, gates.ErrNonInteractive) || !errors.As(e, &ni) || ni.Via != via || len(ni.Failures) != 1 {
				t.Fatalf("Err = %v", e)
			}
		})
	}
	ui := &gates.Outcome{Failures: []gates.GateFailure{{}}}
	if ui.Err("ui") != nil {
		t.Fatal("an interactive failure is a 422 prompt, not an error")
	}
}
