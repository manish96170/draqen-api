package publish_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
	"github.com/manish96170/draqen-api/internal/workflow/validate"
)

func codes(v config.Validation) map[string]bool {
	out := map[string]bool{}
	for _, e := range v.Errors {
		out[e.Code] = true
	}
	return out
}

func TestSnapshotDeterministicAndPauses(t *testing.T) {
	s := newStore()
	sla := &fakeSLA{paused: map[uuid.UUID]bool{id(2): true}}
	d := newDomain(t, s, sla, &fakeRecompute{}, true)
	a, err := d.Snapshot(txCtx(), nil, ws, subject())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := d.Snapshot(txCtx(), nil, ws, subject())
	if string(a) != string(b) {
		t.Fatal("snapshot must be deterministic")
	}
	doc, err := draft.Decode(a)
	if err != nil || len(doc.SLAPauseIDs) != 1 || doc.SLAPauseIDs[0] != id(2) {
		t.Fatalf("pauses %v err %v", doc.SLAPauseIDs, err)
	}
}

func TestSnapshotUnknownWorkflow(t *testing.T) {
	s := newStore()
	s.info.Found = false
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	if _, err := d.Snapshot(txCtx(), nil, ws, subject()); err == nil {
		t.Fatal("a workflow of another workspace is not found")
	}
}

func TestValidateValidDraft(t *testing.T) {
	d := newDomain(t, newStore(), &fakeSLA{}, &fakeRecompute{}, true)
	v, err := d.Validate(txCtx(), nil, ws, subject(), enc(t, edited()))
	if err != nil || !v.OK {
		t.Fatalf("%+v %v", v, err)
	}
}

// TestFactsFailClosed: facts the rows say nothing about are errors, never zero. A removed status with a completed plan is fine; one without is a
// row-level error whatever the counts say.
func TestValidateFactsFromRows(t *testing.T) {
	s := newStore()
	s.issues[id(4)], s.refs[id(4)] = 3, 2
	next := baseDoc()
	next.Statuses = next.Statuses[:3]
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	v, err := d.Validate(txCtx(), nil, ws, subject(), enc(t, next))
	if err != nil {
		t.Fatal(err)
	}
	c := codes(v)
	for _, want := range []string{validate.CodeUnmappedIssues, validate.CodeDeletedReferenced, draft.CodeRemoveNeedsPlan, validate.CodeNoCanceled} {
		if !c[want] {
			t.Fatalf("missing %s in %v", want, c)
		}
	}
}

func TestValidateStrictReachFromTeams(t *testing.T) {
	s := newStore()
	s.teams = []uuid.UUID{id(90)}
	d, err := publish.NewDomain(publish.DomainDeps{Store: s, SLA: &fakeSLA{}, Recompute: &fakeRecompute{}, Modes: fakeModes{id(90): "strict"}, Gates: okGates{}, Entitlements: entFake{true}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := d.Validate(txCtx(), nil, ws, subject(), enc(t, baseDoc()))
	if err != nil {
		t.Fatal(err)
	}
	if !codes(v)[validate.CodeStatusUnreachable] {
		t.Fatalf("a strict team makes the unreachable canceled status an error: %v", codes(v))
	}
}

func TestValidateRoleGroupExistence(t *testing.T) {
	s := newStore()
	gone, here := id(71), id(72)
	s.roles[here] = true
	next := baseDoc()
	next.Transitions[0].AccessMode = "restricted"
	next.Transitions[0].ACL = []draft.Subject{{SubjectType: "role", RoleID: &gone, Effect: "allow"}}
	next.Transitions[1].AccessMode = "restricted"
	next.Transitions[1].ACL = []draft.Subject{{SubjectType: "role", RoleID: &here, Effect: "allow"}}
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	v, err := d.Validate(txCtx(), nil, ws, subject(), enc(t, next))
	if err != nil {
		t.Fatal(err)
	}
	if !codes(v)[validate.CodeACLEmptyAllow] || len(v.Errors) != 1 {
		t.Fatalf("only the transition whose sole role is gone is empty: %+v", v.Errors)
	}
}

func TestValidateArchivedAndBadDoc(t *testing.T) {
	s := newStore()
	s.info.Archived = true
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	v, err := d.Validate(txCtx(), nil, ws, subject(), enc(t, baseDoc()))
	if err != nil || !codes(v)[publish.CodeArchived] {
		t.Fatalf("archived: %+v %v", v, err)
	}
	_, err = d.Validate(txCtx(), nil, ws, subject(), []byte(`{"v":9}`))
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeInternal || len(ae.Fields) != 0 {
		t.Fatalf("a corrupt stored document is the generic internal error: %v", err)
	}
}

func TestNewDomainRequiresEveryCollaborator(t *testing.T) {
	ok := publish.DomainDeps{Store: newStore(), SLA: &fakeSLA{}, Recompute: &fakeRecompute{}, Modes: fakeModes{}, Gates: okGates{}, Entitlements: entFake{}}
	for name, mut := range map[string]func(*publish.DomainDeps){
		"store": func(d *publish.DomainDeps) { d.Store = nil }, "sla": func(d *publish.DomainDeps) { d.SLA = nil },
		"recompute": func(d *publish.DomainDeps) { d.Recompute = nil }, "modes": func(d *publish.DomainDeps) { d.Modes = nil },
		"gates": func(d *publish.DomainDeps) { d.Gates = nil }, "entitlements": func(d *publish.DomainDeps) { d.Entitlements = nil },
	} {
		d := ok
		mut(&d)
		if _, err := publish.NewDomain(d); err == nil {
			t.Fatalf("%s: missing collaborator must fail construction", name)
		}
	}
}
