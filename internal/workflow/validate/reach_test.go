package validate_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

func TestFreeModeNeedsNoEdges(t *testing.T) {
	d := good()
	d.Transitions = nil
	f := strictFacts()
	f.Teams = []validate.TeamUse{{TeamID: id(500), Mode: validate.ModeFree}}
	if r := validate.Run(validate.Input{Draft: d, Facts: f}); !r.OK {
		t.Fatalf("%v", codes(r.Errors))
	}
	f.Teams = []validate.TeamUse{}
	if r := validate.Run(validate.Input{Draft: d, Facts: f}); !r.OK {
		t.Fatal("an unused workflow has no strict teams")
	}
}

func TestWildcardMakesReachable(t *testing.T) {
	d := good()
	d.Transitions = []draft.Transition{edge(10, 1, 2), edge(11, 0, 3), edge(12, 0, 4)}
	if r := validate.Run(validate.Input{Draft: d, Facts: strictFacts()}); !r.OK {
		t.Fatalf("%v", codes(r.Errors))
	}
}

func TestDisabledEdgeDoesNotReach(t *testing.T) {
	d := good()
	d.Transitions[0].IsEnabled = false
	r := validate.Run(validate.Input{Draft: d, Facts: strictFacts()})
	if !has(r.Errors, validate.CodeStatusUnreachable) {
		t.Fatal("a disabled edge is not loaded by the engine (RULE-9)")
	}
}

func TestCycleAndDeepChain(t *testing.T) {
	d := good()
	d.Transitions = append(d.Transitions, edge(13, 3, 1), edge(14, 4, 2))
	if r := validate.Run(validate.Input{Draft: d, Facts: strictFacts()}); !r.OK {
		t.Fatalf("%v", codes(r.Errors))
	}
}

func TestReachAgreesWithEngine(t *testing.T) {
	d := good()
	d.Transitions = d.Transitions[:2] // canceled unreachable
	snap := validate.Snapshot(d)
	un := validate.Unreachable(snap)
	if len(un) != 1 || un[0] != id(4) {
		t.Fatalf("%v", un)
	}
	var _ = (*engine.Snapshot)(snap)
	if snap.Exact(id(1), id(2)) == nil || snap.Exact(id(1), id(4)) != nil {
		t.Fatal("snapshot edges")
	}
	if snap.Default() == nil || snap.Default().ID != id(1) {
		t.Fatal("default")
	}
}

func TestResultShapeAndDeterminism(t *testing.T) {
	d := good()
	d.Statuses[0].IsDefault = false
	d.Statuses[3].Category = "started"
	a := validate.Run(validate.Input{Draft: d, Facts: strictFacts()})
	b := validate.Run(validate.Input{Draft: d, Facts: strictFacts()})
	if len(a.Errors) != len(b.Errors) || a.Errors[0].Code != b.Errors[0].Code {
		t.Fatal("not deterministic")
	}
	if a.Errors[0].MessageKey() != "validation."+a.Errors[0].Code || a.Warnings == nil {
		t.Fatal("shape")
	}
	cv := a.ToConfig()
	if cv.OK || len(cv.Errors) != len(a.Errors) || cv.Errors[0].Message == "" {
		t.Fatal("ToConfig")
	}
}
