package gates_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type stageRec struct {
	calls                int
	overridden, bypassed int
	fail                 error
}

func (r *stageRec) fn(_ context.Context, _ db.Tx, _ *gates.Change, o *gates.Outcome) error {
	r.calls++
	r.overridden, r.bypassed = len(o.Overridden), len(o.Bypassed)
	return r.fail
}

func withRec(r *stageRec, d gates.Deps, p fakePolicy) *gates.Service {
	l := fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}
	return evaluator(l, p, d).WithStager(r.fn)
}

// An applied bypass or override is staged by Evaluate itself, with the caller's tx: there is no Outcome without the staging step.
func TestEvaluateAlwaysStagesAppliedBypassAndOverride(t *testing.T) {
	sys := change()
	sys.Actor.ActorType = "system"
	ov := change()
	ov.Override = &gates.Override{Reason: "r"}
	imp := change()
	imp.Via, imp.BypassGates = "import", true
	cases := map[string]struct {
		ch     *gates.Change
		p      fakePolicy
		over   int
		bypass int
	}{"system bypass": {sys, fakePolicy{}, 0, 1}, "override": {ov, fakePolicy{override: true}, 1, 0}, "importer bypass": {imp, fakePolicy{bypass: true}, 0, 1}}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rec := &stageRec{}
			if _, err := withRec(rec, gates.Deps{}, tc.p).Evaluate(bg, &testkit.Tx{}, tc.ch); err != nil {
				t.Fatal(err)
			}
			if rec.calls != 1 || rec.overridden != tc.over || rec.bypassed != tc.bypass {
				t.Fatalf("%+v", rec)
			}
		})
	}
}

// A staging failure withholds the outcome: the caller gets an error and rolls back, never a passing result.
func TestEvaluateStagingFailureReturnsNoOutcome(t *testing.T) {
	boom := errors.New("audit down")
	sys := change()
	sys.Actor.ActorType = "system"
	out, err := withRec(&stageRec{fail: boom}, gates.Deps{}, fakePolicy{}).Evaluate(bg, &testkit.Tx{}, sys)
	if out != nil || !errors.Is(err, boom) {
		t.Fatalf("%v %v", out, err)
	}
}

// Without a job id a bypass cannot be staged (real stager): Evaluate fails instead of passing unaudited.
func TestEvaluateBypassWithoutJobFails(t *testing.T) {
	sys := change()
	sys.Actor.ActorType = "system"
	l := fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}
	out, err := evaluator(l, fakePolicy{}, gates.Deps{}).Evaluate(bg, &testkit.Tx{}, sys)
	if out != nil || !errors.Is(err, gates.ErrNoJob) {
		t.Fatalf("%v %v", out, err)
	}
}

// Preview never applies: override, importer bypass and system actor all report "would fail", and nothing is staged (no tx is even passed).
func TestPreviewNeverAppliesOverrideOrBypass(t *testing.T) {
	l := fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}
	s := evaluator(l, fakePolicy{override: true, bypass: true}, gates.Deps{})
	for name, mod := range map[string]func(*gates.Change){
		"override": func(c *gates.Change) { c.Override = &gates.Override{Reason: "r"} },
		"bypass":   func(c *gates.Change) { c.Via, c.BypassGates = "import", true },
		"system":   func(c *gates.Change) { c.Actor.ActorType = "system" },
	} {
		ch := change()
		mod(ch)
		p, err := s.Preview(bg, nil, ch)
		if err != nil || p.WouldPass || len(p.Failures) != 1 {
			t.Fatalf("%s: %+v %v", name, p, err)
		}
	}
	p, _ := evaluator(fakeLoader{}, fakePolicy{}, gates.Deps{}).Preview(bg, nil, change())
	if !p.WouldPass {
		t.Fatal("no gates would pass")
	}
}
