package slaadapter_test

import (
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/entitlements"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func TestPaused(t *testing.T) {
	ctx, ws := ctxWS()
	ids := make([]uuid.UUID, 1203)
	p := &fakePort{paused: map[uuid.UUID]bool{}}
	for i := range ids {
		ids[i] = uuid.New()
		p.paused[ids[i]] = i%3 == 0
	}
	a := newAdapter(t, p, nil)
	got, err := a.Paused(ctx, nil, ws, ids)
	if err != nil || len(got) != 401 || p.reads != 3 {
		t.Fatalf("len=%d reads=%d err=%v", len(got), p.reads, err)
	}
	p.reads = 0
	if m, err := a.Paused(ctx, nil, ws, nil); err != nil || len(m) != 0 || p.reads != 0 {
		t.Fatal("empty must not read")
	}
	off := newAdapter(t, p, &entitlements.RequiredError{Feature: "sla"})
	if m, err := off.Paused(ctx, nil, ws, ids); err != nil || len(m) != 0 || p.reads != 0 {
		t.Fatal("not entitled must not read")
	}
}

func TestOrderAndConcurrency(t *testing.T) {
	ctx, _ := ctxWS()
	p := &fakePort{paused: map[uuid.UUID]bool{}}
	a := newAdapter(t, p, nil)
	ids := make([]uuid.UUID, 50)
	for i := range ids {
		ids[i] = uuid.New()
		if err := a.ApplyPause(ctx, nil, chg(ids[i], true), publish.SLASource); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range p.calls {
		if c.ID != ids[i] {
			t.Fatalf("call %d out of order", i)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = a.ApplyPause(ctx, nil, chg(ids[i%len(ids)], i%2 == 0), publish.SLASource)
		}()
	}
	wg.Wait()
}
