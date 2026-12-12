package gates_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/gates"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// RULE-18/RULE-24: a bypass or an override leaves Pending set; Err refuses an unstaged outcome, Stage clears it.
func TestStageContractBypassAndOverrideArePending(t *testing.T) {
	sys := change()
	sys.Actor.ActorType = "system"
	out, err := evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{}, gates.Deps{}).Evaluate(bg, nil, sys)
	if err != nil || !out.Pending() || !errors.Is(out.Err("system"), gates.ErrUnstaged) {
		t.Fatalf("%+v %v", out, err)
	}
	ov := change()
	ov.Override = &gates.Override{Reason: "r"}
	out, _ = evaluator(fakeLoader{exact: edge(gate("c", "comment_required", commentCfg, 0))}, fakePolicy{override: true}, gates.Deps{}).Evaluate(bg, nil, ov)
	if !out.Pending() || !errors.Is(out.Err("ui"), gates.ErrUnstaged) {
		t.Fatalf("%+v", out)
	}
	if (&gates.Outcome{}).Pending() || (&gates.Outcome{}).Err("ui") != nil {
		t.Fatal("a plain pass has nothing pending")
	}
}

func TestStageBypassNeedsJobAndRecordsGrant(t *testing.T) {
	imp := change()
	imp.Via, imp.BypassGates = "import", true
	s := evaluator(fakeLoader{exact: edge(gate("a", "comment_required", commentCfg, 0), gate("b", "comment_required", commentCfg, 1))}, fakePolicy{bypass: true}, gates.Deps{})
	out, err := s.Evaluate(bg, nil, imp)
	if err != nil || len(out.Bypassed) != 2 || out.BypassGrant != id("grant") {
		t.Fatalf("%+v %v", out, err)
	}
	if err := out.Stage(bg, &testkit.Tx{}, imp); !errors.Is(err, gates.ErrNoJob) {
		t.Fatalf("no job id: %v", err)
	}
}
