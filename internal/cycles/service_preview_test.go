package cycles_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/cycles"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

type capN int

func (c capN) Cap(context.Context, db.Querier, uuid.UUID) int { return int(c) }

func TestPreview_ListsOnlyUnfinishedIssuesWithTheTarget(t *testing.T) {
	c := newCEnv(t)
	cy, ids := c.current(t, 4)
	nx := c.next(t)
	p, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Total != 4 || len(p.Issues) != 4 || p.Target == nil || p.Target.ID != nx.ID || p.Default != cycles.ActionRollover || p.WillCreate {
		t.Fatalf("%+v", p)
	}
	_ = ids
	if len(c.mover.calls) != 0 || len(c.ev.Evs) != 2 {
		t.Fatal("the preview wrote")
	}
}

func TestPreview_NoNextCycleSaysItWillBeCreated(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 1)
	p, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 0, "")
	if err != nil || p.Target != nil || !p.WillCreate {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestPreview_PageCap(t *testing.T) {
	c := newCEnv(t)
	c.svc.WithPageCap(capN(10))
	cy, _ := c.current(t, 25)
	p, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 0, "")
	if err != nil || len(p.Issues) > 10 || c.comps.lastFirst != 10 || !p.HasNext || p.Total != 25 {
		t.Fatalf("omitted first with cap 10: %v n=%d first=%d", err, len(p.Issues), c.comps.lastFirst)
	}
	if _, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 11, ""); !errors.Is(err, cycles.ErrPageTooLarge) {
		t.Fatalf("above the cap: %v", err)
	}
	if p, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 10, ""); err != nil || len(p.Issues) != 10 {
		t.Fatalf("at the cap: %v", err)
	}
}

func TestPreview_DefaultIs100WithTheDefaultCap(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 3)
	if _, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 0, ""); err != nil || c.comps.lastFirst != 100 {
		t.Fatalf("%v first=%d", err, c.comps.lastFirst)
	}
	if _, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 101, ""); !errors.Is(err, cycles.ErrPageTooLarge) {
		t.Fatalf("above the default cap: %v", err)
	}
}

func TestPreview_PagesWithTheCursor(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 5)
	var seen = map[uuid.UUID]bool{}
	after := ""
	for pages := 0; pages < 5; pages++ {
		p, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 2, after)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range p.Issues {
			if seen[i.ID] {
				t.Fatal("an issue on two pages")
			}
			seen[i.ID] = true
		}
		if !p.HasNext {
			break
		}
		after = p.EndCursor
	}
	if len(seen) != 5 {
		t.Fatalf("saw %d of 5", len(seen))
	}
}

func TestPreview_DeniedCallerGetsNothing(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 2)
	c.gate.DenyAtoms("cycle.complete")
	if p, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 0, ""); err == nil || len(p.Issues) != 0 {
		t.Fatalf("%v %+v", err, p)
	}
}

func TestPreview_HiddenTeamIsNotFound(t *testing.T) {
	c := newCEnv(t)
	cy, _ := c.current(t, 2)
	c.mem.hidden[teamA] = true
	if _, err := c.svc.CompletePreview(c.ctx, c.tx, cy.ID, 0, ""); !errors.Is(err, cycles.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}
