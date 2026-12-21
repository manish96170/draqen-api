package validate_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

func addGate(i *validate.Input, typ, cfg string) {
	g := draft.Gate{ID: id(70), TransitionID: i.Draft.Transitions[0].ID, GateType: typ, Config: json.RawMessage(cfg), ConfigSchemaVersion: 1, IsEnabled: true}
	i.Draft.Transitions[0].Gates = append(i.Draft.Transitions[0].Gates, g)
}

func TestGoodGatePasses(t *testing.T) {
	in := validate.Input{Draft: good(), Facts: strictFacts()}
	addGate(&in, "comment_required", `{"visibility":"external","min_length":5,"must_be_new_in_this_change":true}`)
	if r := validate.Run(in); !r.OK {
		t.Fatalf("%v", codes(r.Errors))
	}
}

func TestPlannedRemovalIsFine(t *testing.T) {
	l := good()
	l.Statuses = append(l.Statuses, st(5, "started", false))
	d := good()
	d.Deletions = []draft.Deletion{{StatusID: id(5), PlanID: id(80)}}
	in := validate.Input{Live: &l, Draft: d, Facts: strictFacts()}
	in.Facts.IssueCount = map[uuid.UUID]int{id(5): 0}
	if r := validate.Run(in); !r.OK {
		t.Fatalf("%v", codes(r.Errors))
	}
}

func TestGateOfAnotherTransitionIsInternalNotACode(t *testing.T) {
	in := validate.Input{Draft: good(), Facts: strictFacts()}
	addGate(&in, "comment_required", `{"visibility":"external","min_length":5,"must_be_new_in_this_change":true}`)
	in.Draft.Transitions[0].Gates[0].TransitionID = id(99)
	r := validate.Run(in)
	if r.OK || r.Fault == nil || len(r.Errors) != 0 {
		t.Fatalf("want an internal fault and no public code: ok=%v fault=%v errors=%v", r.OK, r.Fault, codes(r.Errors))
	}
}
