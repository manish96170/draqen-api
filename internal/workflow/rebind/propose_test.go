package rebind_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/engine"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

func TestProposeByNameThenCategoryThenDefault(t *testing.T) {
	from := []*engine.Status{st(oldA, "unstarted", "Todo", true), st(oldB, "started", "Doing", false), st(oldC, "canceled", "Won't do", false)}
	to := []*engine.Status{st(newA, "unstarted", "Open", true), st(newB, "started", "doing", false), st(id("x"), "started", "Review", false)}
	got := rebind.Propose(from, to)
	want := []rebind.Pair{{From: oldA, To: newA, Basis: rebind.BasisSameCat}, {From: oldB, To: newB, Basis: rebind.BasisSameName},
		{From: oldC, To: newA, Basis: rebind.BasisDefault}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("pair %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestProposeLeavesStatusUnmappedWithoutDefault(t *testing.T) {
	got := rebind.Propose([]*engine.Status{st(oldC, "canceled", "x", false)}, []*engine.Status{st(newA, "started", "x", false)})
	if len(got) != 0 {
		t.Fatalf("a status with no category match and no default must stay unmapped, got %+v", got)
	}
}

func TestUnmappedRequiresLiveTargetOfNewWorkflow(t *testing.T) {
	used := []rebind.Used{{StatusID: oldB, Count: 2}, {StatusID: oldA, Count: 5}, {StatusID: oldC, Count: 0}}
	targets := map[uuid.UUID]bool{newA: true}
	mapping := []rebind.Pair{{From: oldA, To: newA}, {From: oldB, To: id("foreign")}}
	miss := rebind.Unmapped(typ, used, mapping, targets)
	if len(miss) != 1 || miss[0].FromStatusID != oldB || miss[0].IssueCount != 2 || miss[0].IssueTypeID != typ {
		t.Fatalf("a pair to a status outside the new workflow must not cover; got %+v", miss)
	}
	if got := rebind.Unmapped(typ, used, nil, targets); len(got) != 2 {
		t.Fatalf("empty mapping misses every used status, got %+v", got)
	}
	if got := rebind.Unmapped(typ, used, []rebind.Pair{{From: oldA, To: newA}, {From: oldB, To: newA}}, targets); len(got) != 0 {
		t.Fatalf("complete mapping misses nothing, got %+v", got)
	}
}

func TestPlannerRequiresAuthorizer(t *testing.T) {
	if _, err := rebind.NewPlanner(nil, fakeStatuses{}); err == nil {
		t.Fatal("nil authorizer accepted")
	}
}
