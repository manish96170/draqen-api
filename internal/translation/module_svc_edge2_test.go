package translation_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

// ctxLedger refuses every call whose context is done, like a database would.
type ctxLedger struct{ *store.MemLedger }

func (l ctxLedger) Commit(c context.Context, res translation.Reservation, o translation.Outcome) (bool, error) {
	if err := c.Err(); err != nil {
		return false, err
	}
	return l.MemLedger.Commit(c, res, o)
}

type corruptCache struct{ translation.CacheStore }

func (c corruptCache) GetMany(x context.Context, ws uuid.UUID, k [][32]byte, d int) (map[[32]byte]translation.CacheEntry, error) {
	got, err := c.CacheStore.GetMany(x, ws, k, d)
	for key, e := range got {
		e.TranslatedText = "garbage"
		got[key] = e
	}
	return got, err
}

func TestCancelledCallStillSettlesThroughADatabaseThatChecksTheContext(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.block = make(chan struct{})
	led := store.NewMemLedger()
	b, err := translation.NewBudget(translation.BudgetDeps{Ledger: ctxLedger{led}, Clock: r0(), Plan: func(context.Context, uuid.UUID) (int64, bool) { return 0, false }})
	if err != nil {
		t.Fatal(err)
	}
	r := newRigB(t, b, led, &meter{}, r0(), nil, refOf(t, "p1", p))
	cctx, cancel := context.WithCancel(ctx)
	errc := make(chan error, 1)
	go func() {
		_, err := r.svc.TranslateDoc(cctx, skActor, docIn("en", "Fourteen chars"))
		errc <- err
	}()
	for p.calls() == 0 {
		runtime.Gosched()
	}
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) || led.Usage(wsA, month, "p1").Chars != 0 {
		t.Fatalf("err %v usage %+v", err, led.Usage(wsA, month, "p1"))
	}
}

func TestExpiredDeadlineStagesATimeoutEvent(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	dctx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	_, err := r.svc.TranslateDoc(dctx, skActor, docIn("en", "Hello there friend"))
	if !errors.Is(err, context.DeadlineExceeded) || len(r.ev.bad) != 1 || r.ev.bad[0].ErrorCode != "timeout" || r.svc.EventErrors() != 0 {
		t.Fatalf("err %v events %+v event errors %d", err, r.ev.bad, r.svc.EventErrors())
	}
}

func TestCorruptCacheEntryIsAMissNotABrokenDoc(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	b, led, m, clk := newBudget(t, nil)
	r := newRigB(t, b, led, m, clk, corruptCache{store.NewMemCache(clk)}, refOf(t, "p1", p))
	in := docIn("en", "Read https://example.com/a now please")
	mustDoc(t, r, in)
	res := mustDoc(t, r, in)
	if res.CacheHit || p.calls() != 2 || textsOf(t, res.Doc)[0] != "[es] Read https://example.com/a now please" {
		t.Fatalf("calls %d %+v", p.calls(), textsOf(t, res.Doc))
	}
}
