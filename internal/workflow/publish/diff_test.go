package publish_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func TestDiffEmpty(t *testing.T) {
	if p := publish.Diff(id(1), baseDoc(), baseDoc()); !p.Empty() {
		t.Fatalf("identical documents must give an empty plan: %+v", p)
	}
}

func TestDiffStatuses(t *testing.T) {
	next := baseDoc()
	next.Statuses[1].Color = "#010203"
	next.Statuses[2].Category = "canceled"
	next.Statuses = append(next.Statuses, st(5, "unstarted", false, "e"))
	p := publish.Diff(id(1), baseDoc(), next)
	if len(p.StatusAdded) != 1 || p.StatusAdded[0].ID != id(5) {
		t.Fatalf("added: %+v", p.StatusAdded)
	}
	byID := map[uuid.UUID][]string{}
	for _, c := range p.StatusUpdated {
		byID[c.New.ID] = c.Fields
	}
	if got := byID[id(2)]; len(got) != 1 || got[0] != "color" {
		t.Fatalf("color change: %v", got)
	}
	if got := byID[id(3)]; len(got) != 1 || got[0] != "category" {
		t.Fatalf("category change: %v", got)
	}
	if len(p.CategoryChanged) != 1 || p.CategoryChanged[0] != id(3) {
		t.Fatalf("category recompute: %v", p.CategoryChanged)
	}
}

func TestDiffRemovedStatus(t *testing.T) {
	next := baseDoc()
	next.Statuses = next.Statuses[:3]
	p := publish.Diff(id(1), baseDoc(), next)
	if len(p.StatusRemoved) != 1 || p.StatusRemoved[0].ID != id(4) {
		t.Fatalf("removed: %+v", p.StatusRemoved)
	}
}

func TestDiffReorder(t *testing.T) {
	next := baseDoc()
	next.Statuses[0].SortKey, next.Statuses[1].SortKey = "b", "a"
	p := publish.Diff(id(1), baseDoc(), next)
	if !p.Reordered || len(p.Order) != 4 {
		t.Fatalf("reordered %v order %v", p.Reordered, p.Order)
	}
	if q := publish.Diff(id(1), baseDoc(), baseDoc()); q.Reordered {
		t.Fatal("same order must not reorder")
	}
}

func TestDiffTransitionsAndACL(t *testing.T) {
	next := baseDoc()
	next.Transitions[0].AccessMode = "restricted"
	role := id(70)
	next.Transitions[0].ACL = []draft.Subject{{SubjectType: "role", RoleID: &role, Effect: "allow"}}
	next.Transitions = append(next.Transitions[:1], edge(13, 1, 3))
	p := publish.Diff(id(1), baseDoc(), next)
	if len(p.TransAdded) != 1 || len(p.TransUpdated) != 1 || len(p.TransRemoved) != 1 || len(p.ACLReplaced) != 1 {
		t.Fatalf("added %d updated %d removed %d acl %d", len(p.TransAdded), len(p.TransUpdated), len(p.TransRemoved), len(p.ACLReplaced))
	}
	if p.TransRemoved[0].ID != id(12) {
		t.Fatalf("removed %v", p.TransRemoved[0].ID)
	}
}

func gate(n, tr int, typ string) draft.Gate {
	return draft.Gate{ID: id(n), TransitionID: id(tr), GateType: typ, Config: []byte(`{"min_length":3}`), ConfigSchemaVersion: 1, IsEnabled: true}
}

func TestDiffGates(t *testing.T) {
	live := baseDoc()
	live.Transitions[0].Gates = []draft.Gate{gate(30, 11, "comment_required"), gate(31, 11, "comment_required")}
	next := baseDoc()
	changed := gate(30, 11, "comment_required")
	changed.Config = []byte(`{"min_length":9}`)
	moved := gate(31, 12, "comment_required")
	next.Transitions[0].Gates = []draft.Gate{changed}
	next.Transitions[1].Gates = []draft.Gate{moved, gate(32, 12, "pr_merged")}
	p := publish.Diff(id(1), live, next)
	if len(p.GatesUpdated) != 1 || p.GatesUpdated[0].ID != id(30) {
		t.Fatalf("updated: %+v", p.GatesUpdated)
	}
	if len(p.GatesAdded) != 2 || len(p.GatesRemoved) != 1 || p.GatesRemoved[0].ID != id(31) {
		t.Fatalf("added %d removed %+v (a gate on another transition is remove+add)", len(p.GatesAdded), p.GatesRemoved)
	}
}

func TestDiffPauses(t *testing.T) {
	live := baseDoc()
	live.SLAPauseIDs = []uuid.UUID{id(2)}
	next := baseDoc()
	next.SLAPauseIDs = []uuid.UUID{id(3)}
	p := publish.Diff(id(1), live, next)
	if len(p.Pauses) != 2 {
		t.Fatalf("pauses: %+v", p.Pauses)
	}
	for _, c := range p.Pauses {
		if c.AppliesTo != "resolution" || c.ReasonKey != "waiting_on_customer" || c.Enabled != (c.StatusID == id(3)) {
			t.Fatalf("toggle %+v", c)
		}
	}
	var fields []string
	for _, c := range p.StatusUpdated {
		fields = append(fields, c.Fields...)
	}
	if len(fields) != 2 || fields[0] != "sla_pause" {
		t.Fatalf("status.updated must carry sla_pause: %v", fields)
	}
}

func TestDiffMeta(t *testing.T) {
	next := baseDoc()
	next.Workflow.NameI18n = map[string]string{"en": "Renamed"}
	if p := publish.Diff(id(1), baseDoc(), next); !p.MetaChanged || p.Meta.NameI18n["en"] != "Renamed" {
		t.Fatalf("meta: %+v", p)
	}
}
