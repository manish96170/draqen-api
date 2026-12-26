package cycles_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
)

func srcRow(u uuid.UUID, c float64) cycles.CapacityRow {
	return cycles.CapacityRow{UserID: u, Capacity: c, Availability: 90, TimeOffDays: 2, Note: ptr("x")}
}

func newCopyEnv(t *testing.T) (*capEnv, cycles.Cycle) {
	e := newCapEnv(t)
	prev := e.create(t, teamB, 10, 7)
	next := e.create(t, teamB, 30, 7)
	e.cap.prev[teamB] = prev.ID
	e.cap.source[prev.ID] = []cycles.CapacityRow{srcRow(uA, 20), srcRow(uB, 5)}
	return e, next
}

func TestCopyForwardCopiesWithoutTimeOffOrNoteAndRefreshesTheTotal(t *testing.T) {
	e, next := newCopyEnv(t)
	res, err := e.svc.CopyForward(e.system(), e.tx, next.ID)
	if err != nil || res.Copied != 2 || res.Truncated {
		t.Fatalf("%+v %v", res, err)
	}
	r := e.cap.rows[next.ID][uA]
	if !r.AutoCopied || r.Capacity != 20 || r.Availability != 90 || r.TimeOffDays != 0 || r.Note != nil {
		t.Fatalf("%+v", r)
	}
	if e.cap.totals[next.ID] != 25 {
		t.Fatalf("total %v", e.cap.totals[next.ID])
	}
	if _, ok := e.cap.setBy[next.ID][uA]; ok {
		t.Fatal("a copied row has no set_by")
	}
}

func TestCopyForwardTwiceIsIdempotentAndKeepsEditedRows(t *testing.T) {
	e, next := newCopyEnv(t)
	if _, err := e.svc.CopyForward(e.system(), e.tx, next.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.PutCapacity(e.as(e.me), e.tx, next.ID, []cycles.CapacityInput{row(uA, 99)}); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.CopyForward(e.system(), e.tx, next.ID)
	if err != nil || res.Copied != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	if r := e.cap.rows[next.ID][uA]; r.Capacity != 99 || r.AutoCopied {
		t.Fatalf("an edited row was overwritten: %+v", r)
	}
}

func TestCopyForwardIsBounded(t *testing.T) {
	e, next := newCopyEnv(t)
	var src []cycles.CapacityRow
	for i := 0; i < cycles.MaxCopyRows+5; i++ {
		src = append(src, srcRow(uuid.New(), 1))
	}
	e.cap.source[e.cap.prev[teamB]] = src
	res, err := e.svc.CopyForward(e.system(), e.tx, next.ID)
	if err != nil || res.Copied != cycles.MaxCopyRows || !res.Truncated {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestCopyForwardWithoutAPreviousCycleOrWithAnotherUnitCopiesNothing(t *testing.T) {
	e, next := newCopyEnv(t)
	delete(e.cap.prev, teamB)
	if res, err := e.svc.CopyForward(e.system(), e.tx, next.ID); err != nil || res.Copied != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	e2, next2 := newCopyEnv(t)
	e2.mem.mu.Lock()
	p := e2.mem.rows[e2.cap.prev[teamB]]
	p.CapacityUnit = cycles.UnitHours
	e2.mem.rows[p.ID] = p
	e2.mem.mu.Unlock()
	if res, err := e2.svc.CopyForward(e2.system(), e2.tx, next2.ID); err != nil || res.Copied != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestCopyForwardIsASystemOperation(t *testing.T) {
	e, next := newCopyEnv(t)
	if _, err := e.svc.CopyForward(e.as(e.me), e.tx, next.ID); !errors.Is(err, cycles.ErrSystemOnly) {
		t.Fatalf("%v", err)
	}
	if len(e.cap.rows[next.ID]) != 0 {
		t.Fatal("a user copied")
	}
}

func TestCopyForwardOfAnotherWorkspaceCycleIsNotFound(t *testing.T) {
	e, _ := newCopyEnv(t)
	if _, err := e.svc.CopyForward(e.system(), e.tx, uuid.New()); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}
