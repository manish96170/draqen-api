package validate_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

func removedInput(issues, refs map[uuid.UUID]int) validate.Input {
	l := good()
	l.Statuses = append(l.Statuses, st(5, "started", false))
	in := validate.Input{Live: &l, Draft: good(), Facts: strictFacts()}
	in.Facts.IssueCount, in.Facts.References = issues, refs
	return in
}

func TestAbsentRemovedFactsFailClosed(t *testing.T) {
	zero := map[uuid.UUID]int{id(5): 0}
	for name, in := range map[string]validate.Input{
		"nil both":       removedInput(nil, nil),
		"missing key":    removedInput(map[uuid.UUID]int{id(9): 0}, zero),
		"no references":  removedInput(zero, nil),
		"no issue count": removedInput(nil, zero),
	} {
		r := validate.Run(in)
		if r.OK || r.Fault == nil || len(r.Errors) != 0 {
			t.Errorf("%s: want an internal fault and no public code, got %v", name, codes(r.Errors))
		}
	}
	if r := validate.Run(removedInput(zero, zero)); !r.OK {
		t.Fatalf("explicit zero passes: %v", codes(r.Errors))
	}
}

func TestAbsentOtherFactsFailClosed(t *testing.T) {
	in := validate.Input{Draft: good(), Facts: strictFacts()}
	in.Facts.Teams = nil
	if r := validate.Run(in); r.OK || r.Fault == nil || len(r.Errors) != 0 {
		t.Fatal("teams")
	}
	in = validate.Input{Draft: good(), Facts: strictFacts()}
	r, g := id(60), id(61)
	in.Draft.Transitions[0].AccessMode = "restricted"
	in.Draft.Transitions[0].ACL = []draft.Subject{{SubjectType: "role", RoleID: &r, Effect: "allow"}, {SubjectType: "group", GroupID: &g, Effect: "allow"}}
	res := validate.Run(in)
	if res.OK || res.Fault == nil || has(res.Errors, "workflow.validation_facts_missing") {
		t.Fatalf("role/group existence: %v", codes(res.Errors))
	}
	in = validate.Input{Draft: good(), Facts: strictFacts()}
	in.Facts.Gates, in.Facts.HasEntitlement = nil, nil
	addGate(&in, "comment_required", `{"visibility":"external","min_length":5,"must_be_new_in_this_change":true}`)
	if res = validate.Run(in); res.OK {
		t.Fatal("no gate checker must fail closed")
	}
}
