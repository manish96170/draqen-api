package publish_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

// RULE-58: a soft-deleted status of this workflow comes back; one a newer plan still names, or another workflow's, does not.
func TestClassifyRevival(t *testing.T) {
	s := newStore()
	next := baseDoc()
	next.Statuses = append(next.Statuses, st(5, "started", false, "e"), st(6, "started", false, "f"), st(7, "started", false, "g"), st(8, "started", false, "h"))
	s.states[id(5)] = publish.StatusState{Workflow: id(1), Deleted: true}
	s.states[id(6)] = publish.StatusState{Workflow: id(1), Deleted: true, Planned: true}
	s.states[id(7)] = publish.StatusState{Workflow: id(99), Deleted: true}
	s.states[id(8)] = publish.StatusState{Workflow: id(1)}
	rev, err := publish.Classify(txCtx(), nil, s, ws, id(1), baseDoc(), next)
	if err != nil {
		t.Fatal(err)
	}
	if !rev.Revive[id(5)] || len(rev.Revive) != 1 {
		t.Fatalf("revive %v", rev.Revive)
	}
	if len(rev.Blocked) != 3 {
		t.Fatalf("blocked %v", rev.Blocked)
	}
}

func TestApplyRevivesAndRefuses(t *testing.T) {
	s := newStore()
	next := baseDoc()
	next.Statuses = append(next.Statuses, st(5, "started", false, "e"))
	s.states[id(5)] = publish.StatusState{Workflow: id(1), Deleted: true}
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	em := &recEmitter{}
	if _, err := d.ApplyWith(txCtx(), nil, em, ws, subject(), enc(t, next)); err != nil {
		t.Fatal(err)
	}
	p := s.wrote[0]
	if len(p.StatusRevived) != 1 || len(p.StatusAdded) != 0 {
		t.Fatalf("revived %d added %d", len(p.StatusRevived), len(p.StatusAdded))
	}
	s.states[id(5)] = publish.StatusState{Workflow: id(1), Deleted: true, Planned: true}
	s.wrote = nil
	_, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, next))
	var ae *apperr.Error
	if !errors.As(err, &ae) || len(ae.Fields) != 1 || ae.Fields[0].Code != publish.CodeRestoreDeleted || ae.Status != 422 || len(s.wrote) != 0 {
		t.Fatalf("err %v wrote %d", err, len(s.wrote))
	}
}

func TestValidateReportsRestoreDeleted(t *testing.T) {
	s := newStore()
	next := baseDoc()
	next.Statuses = append(next.Statuses, st(5, "started", false, "e"))
	s.states[id(5)] = publish.StatusState{Workflow: id(99), Deleted: true}
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	v, err := d.Validate(txCtx(), nil, ws, subject(), enc(t, next))
	if err != nil || v.OK || !codes(v)[publish.CodeRestoreDeleted] {
		t.Fatalf("%+v %v", v, err)
	}
}
