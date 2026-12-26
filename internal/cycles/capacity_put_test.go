package cycles_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
)

var (
	uA = uuid.MustParse("00000000-0000-4000-8000-0000000000c1")
	uB = uuid.MustParse("00000000-0000-4000-8000-0000000000c2")
)

func isForbidden(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Code == apperr.CodeForbidden
}

func fieldCode(err error) string {
	var fe *cycles.FieldError
	if errors.As(err, &fe) {
		return fe.Path + ":" + fe.Code
	}
	return ""
}

func TestPutWritesRowsSetByTheActorAndStagesOneEventPerRow(t *testing.T) {
	e := newCapEnv(t)
	res, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 20), row(uB, 10.456)})
	if err != nil || res.Changed != 2 || len(res.List.Rows) != 2 {
		t.Fatalf("put %+v %v", res, err)
	}
	for _, u := range []uuid.UUID{uA, uB} {
		if got := e.cap.setBy[e.cy.ID][u]; got == nil || *got != e.me {
			t.Fatalf("set_by of %s is %v, want the actor", u, got)
		}
	}
	if r := e.cap.rows[e.cy.ID][uB]; r.Capacity != 10.46 || r.Availability != 100 {
		t.Fatalf("stored %+v", r)
	}
	if res.List.CapacityTotal != 30.46 || e.cap.totals[e.cy.ID] != 30.46 {
		t.Fatalf("totals %v %v", res.List.CapacityTotal, e.cap.totals[e.cy.ID])
	}
	n := 0
	for _, ev := range e.ev.Evs {
		if ev.Type == "capacity.updated" {
			n++
			if ev.Payload.(map[string]any)["previous"] != nil {
				t.Fatalf("a new row has a previous: %v", ev.Payload)
			}
		}
	}
	if n != 2 {
		t.Fatalf("events %v", e.ev.types())
	}
}

func TestPutSameRowsAgainWritesAndEmitsNothing(t *testing.T) {
	e := newCapEnv(t)
	in := []cycles.CapacityInput{row(uA, 20)}
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, in); err != nil {
		t.Fatal(err)
	}
	before, up := len(e.ev.Evs), e.cap.upserts
	res, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, in)
	if err != nil || res.Changed != 0 || len(e.ev.Evs) != before || e.cap.upserts != up {
		t.Fatalf("repeat changed %d events %d upserts %d %v", res.Changed, len(e.ev.Evs)-before, e.cap.upserts-up, err)
	}
	res, err = e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 25)})
	if err != nil || res.Changed != 1 {
		t.Fatal(res, err)
	}
	last := e.ev.Evs[len(e.ev.Evs)-1].Payload.(map[string]any)
	if last["previous"] != 20.0 || last["capacity"] != 25.0 {
		t.Fatalf("event %v", last)
	}
}

func TestOwnOnlyWithAForeignRowIsForbiddenAndWritesNothing(t *testing.T) {
	e := newCapEnv(t)
	e.gate.ownOnly = true
	_, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(e.me, 8), row(uB, 9)})
	if !isForbidden(err) {
		t.Fatalf("mixed request: %v", err)
	}
	if e.cap.upserts != 0 || len(e.cap.rows[e.cy.ID]) != 0 || len(e.ev.Evs) != 0 {
		t.Fatalf("a denied request wrote something: upserts %d rows %v events %v", e.cap.upserts, e.cap.rows, e.ev.types())
	}
	if res, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(e.me, 8)}); err != nil || res.Changed != 1 {
		t.Fatalf("own row: %+v %v", res, err)
	}
}

func TestOwnOnlyDecisionIsMadeBeforeAnyMemberLookup(t *testing.T) {
	e := newCapEnv(t)
	e.gate.ownOnly = true
	e.cap.all = false // uB is not a member of the team: the answer must still be the denial, not a validation problem that names uB
	_, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uB, 9)})
	if !isForbidden(err) {
		t.Fatalf("foreign row of an unknown member: %v", err)
	}
}

func TestOneAuthzCallAskingTheEditAtomWithTheTeam(t *testing.T) {
	e := newCapEnv(t)
	if _, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 1)}); err != nil {
		t.Fatal(err)
	}
	if len(e.gate.asked) != 1 || e.gate.asked[0] != "cycle.capacity.edit" || e.gate.scopes[0].TeamID != teamA {
		t.Fatalf("asked %v %+v", e.gate.asked, e.gate.scopes)
	}
}

func TestPutDeniedAtomIs403AndNothingIsWritten(t *testing.T) {
	e := newCapEnv(t)
	e.env.gate.DenyAtoms("cycle.capacity.edit")
	_, err := e.svc.PutCapacity(e.ctx, e.tx, e.cy.ID, []cycles.CapacityInput{row(uA, 1)})
	if !isForbidden(err) || e.cap.upserts != 0 {
		t.Fatalf("%v upserts %d", err, e.cap.upserts)
	}
}
