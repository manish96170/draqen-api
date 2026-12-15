package publish_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func subject() config.Subject { return publish.Subject(id(1)) }

func edited() draft.Doc {
	d := baseDoc()
	d.Statuses[1].Color = "#010203"
	d.Statuses[1].Category = "unstarted"
	d.Statuses = append(d.Statuses, st(5, "unstarted", false, "e"))
	d.SLAPauseIDs = []uuid.UUID{id(2)}
	d.Workflow.NameI18n = map[string]string{"en": "Renamed"}
	return d
}

// TestApplyOrderAndEvents: rows first (lock, write), then the SLA hook, then the recompute job, then events with origin publish (acceptance 1).
func TestApplyOrderAndEvents(t *testing.T) {
	s, sla, rc := newStore(), &fakeSLA{}, &fakeRecompute{}
	sla.order = s.order
	d := newDomain(t, s, sla, rc, true)
	em := &recEmitter{}
	if _, err := d.ApplyWith(txCtx(), nil, em, ws, subject(), enc(t, edited())); err != nil {
		t.Fatal(err)
	}
	if got := *s.order; len(got) != 3 || got[0] != "lock" || got[1] != "write" || got[2] != "sla" {
		t.Fatalf("order %v", got)
	}
	if len(rc.calls) != 1 || len(rc.calls[0]) != 1 || rc.calls[0][0] != id(2) {
		t.Fatalf("recompute %v", rc.calls)
	}
	types := map[string]int{}
	for i, ev := range em.got {
		types[ev.Type]++
		if em.meta[i] != "publish" {
			t.Fatalf("%s has origin %q, want publish", ev.Type, em.meta[i])
		}
	}
	for typ, n := range map[string]int{"workflow.updated": 1, "status.created": 1, "status.updated": 1, "status.reordered": 1} {
		if types[typ] != n {
			t.Fatalf("%s x%d, want %d (%v)", typ, types[typ], n, types)
		}
	}
	if len(sla.calls) != 1 || !sla.calls[0].Enabled || sla.calls[0].StatusID != id(2) {
		t.Fatalf("sla %+v", sla.calls)
	}
}

// TestApplySLAFailureFailsPublish: the hook error is returned (the engine then rolls the transaction back, nothing is committed) and no event or job
// is staged after it (acceptance 3, fake side; the database side is in rollback_dbtest_test.go).
func TestApplySLAFailureFailsPublish(t *testing.T) {
	boom := errors.New("sla down")
	s, sla, rc := newStore(), &fakeSLA{fail: boom}, &fakeRecompute{}
	d := newDomain(t, s, sla, rc, true)
	em := &recEmitter{}
	_, err := d.ApplyWith(txCtx(), nil, em, ws, subject(), enc(t, edited()))
	if !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	if len(em.got) != 0 || len(rc.calls) != 0 {
		t.Fatalf("nothing may be staged after the failed write-through: %d events %d jobs", len(em.got), len(rc.calls))
	}
}

func TestApplyUnavailableSLAFailsClosed(t *testing.T) {
	s := newStore()
	d, err := publish.NewDomain(publish.DomainDeps{Store: s, SLA: publish.UnavailableSLA{}, Recompute: &fakeRecompute{}, Modes: fakeModes{}, Gates: okGates{}, Entitlements: entFake{true}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, edited())); !errors.Is(err, publish.ErrSLAUnavailable) {
		t.Fatalf("err %v", err)
	}
	if _, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, baseDoc())); err != nil {
		t.Fatalf("no toggle changes: the unavailable port is never asked: %v", err)
	}
}

func TestApplyWriteFailureStagesNothing(t *testing.T) {
	s := newStore()
	s.failErr = errors.New("db down")
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	em := &recEmitter{}
	if _, err := d.ApplyWith(txCtx(), nil, em, ws, subject(), enc(t, edited())); !errors.Is(err, s.failErr) || len(em.got) != 0 {
		t.Fatalf("err %v events %d", err, len(em.got))
	}
}

func TestApplyRecomputeFailureFailsPublish(t *testing.T) {
	boom := errors.New("queue down")
	d := newDomain(t, newStore(), &fakeSLA{}, &fakeRecompute{fail: boom}, true)
	if _, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, edited())); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
}

func TestApplyRefusesRemovalWithoutPlan(t *testing.T) {
	next := baseDoc()
	next.Statuses = next.Statuses[:3]
	s := newStore()
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	_, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, next))
	if !errors.Is(err, publish.ErrRemovalNeedsPlan) || len(s.wrote) != 0 {
		t.Fatalf("err %v wrote %d", err, len(s.wrote))
	}
}

func TestApplyRefusesArchived(t *testing.T) {
	s := newStore()
	s.info.Archived = true
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	if _, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, edited())); err == nil || len(s.wrote) != 0 {
		t.Fatalf("archived workflow must not publish: %v", err)
	}
}

func TestApplyUnknownWorkflowNotFound(t *testing.T) {
	s := newStore()
	s.info.Found = false
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	if _, err := d.ApplyWith(txCtx(), nil, &recEmitter{}, ws, subject(), enc(t, edited())); err == nil || len(s.wrote) != 0 {
		t.Fatalf("err %v", err)
	}
}

func TestApplyReplayIsNoOp(t *testing.T) {
	s := newStore()
	d := newDomain(t, s, &fakeSLA{}, &fakeRecompute{}, true)
	em := &recEmitter{}
	if _, err := d.ApplyWith(txCtx(), nil, em, ws, subject(), enc(t, baseDoc())); err != nil {
		t.Fatal(err)
	}
	if len(em.got) != 0 || len(s.wrote) != 1 || !s.wrote[0].Empty() {
		t.Fatalf("a draft equal to live publishes an empty plan and no events: %d events", len(em.got))
	}
}

func TestEventsContent(t *testing.T) {
	p := publish.Diff(id(1), baseDoc(), edited())
	p.Version = 5
	evs := publish.Events(p)
	for _, ev := range evs {
		if ev.IdempotencyKey == "" || ev.Entity.ID == uuid.Nil {
			t.Fatalf("%s lacks key or entity", ev.Type)
		}
		if (ev.Type != "status.reordered") != (ev.Audit != nil) {
			t.Fatalf("%s audit row mismatch (the catalogue marks status.reordered as not audited)", ev.Type)
		}
	}
	var upd map[string]any
	for _, ev := range evs {
		if ev.Type == "status.updated" && ev.Entity.ID == id(2) {
			upd = ev.Payload.(map[string]any)
		}
	}
	if ch, _ := upd["changed"].([]string); len(ch) != 3 || ch[2] != "sla_pause" {
		t.Fatalf("status.updated.changed must include sla_pause: %v", upd["changed"])
	}
}
