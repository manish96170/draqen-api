package translation_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

func sameID(texts ...string) translation.DocInput {
	in := docIn("en", texts...)
	in.RequestID = "same"
	return in
}

func TestReusedRequestIDWithFailingProviderLeavesUsageUnchanged(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.fn = func(string) (string, error) { return "", providers.ErrTransient }
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.CacheIdleDays = 0
	for i := 0; i < 3; i++ {
		if _, err := r.svc.TranslateDoc(ctx, skActor, sameID("Fourteen chars", "Another fourteen")); !errors.Is(err, translation.ErrProviderUnavail) {
			t.Fatal(err)
		}
		if u := r.led.Usage(wsA, month, "p1"); u.Chars != 0 {
			t.Fatalf("call %d leaked a reservation: %+v", i, u)
		}
	}
	if r.svc.Degraded() != 0 {
		t.Fatalf("degraded %d", r.svc.Degraded())
	}
}

func TestReusedRequestIDAfterSuccessChargesEveryProviderCall(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.CacheIdleDays = 0
	for i := 0; i < 3; i++ {
		mustDoc(t, r, sameID("Fourteen chars"))
	}
	if u := r.led.Usage(wsA, month, "p1"); u.Chars != 42 || u.Requests != 3 || p.calls() != 3 {
		t.Fatalf("usage %+v calls %d", u, p.calls())
	}
	if r.meter.plan.Load() != 42 {
		t.Fatalf("meter %d", r.meter.plan.Load())
	}
}

func TestConcurrentCallsWithOneRequestID(t *testing.T) {
	fail := newSpy(providers.KindGoogle)
	fail.fn = func(string) (string, error) { return "", providers.ErrTransient }
	r := newRig(t, nil, refOf(t, "p1", fail))
	r.ws.set.CacheIdleDays = 0
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.svc.TranslateDoc(ctx, skActor, sameID("Fourteen chars"))
		}()
	}
	wg.Wait()
	if u := r.led.Usage(wsA, month, "p1"); u.Chars != 0 {
		t.Fatalf("usage %+v", u)
	}
}

// ledgerSkip reports applied=false for the first Commit, as if the id had been settled before.
type ledgerSkip struct {
	*store.MemLedger
	once sync.Once
}

func (l *ledgerSkip) Commit(c context.Context, res translation.Reservation, o translation.Outcome) (bool, error) {
	skipped := false
	l.once.Do(func() { skipped = true })
	if skipped {
		return false, nil
	}
	return l.MemLedger.Commit(c, res, o)
}

func TestNotAppliedSettleIsCountedAndReleasedUnderAnotherID(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.fn = func(string) (string, error) { return "", providers.ErrTransient }
	led := store.NewMemLedger()
	b, err := translation.NewBudget(translation.BudgetDeps{Ledger: &ledgerSkip{MemLedger: led}, Clock: r0(),
		Plan: func(context.Context, uuid.UUID) (int64, bool) { return 0, false }})
	if err != nil {
		t.Fatal(err)
	}
	r := newRigB(t, b, led, &meter{}, r0(), nil, refOf(t, "p1", p))
	_, _ = r.svc.TranslateDoc(ctx, skActor, docIn("en", "Fourteen chars"))
	if r.svc.Degraded() != 1 || led.Usage(wsA, month, "p1").Chars != 0 {
		t.Fatalf("degraded %d usage %+v", r.svc.Degraded(), led.Usage(wsA, month, "p1"))
	}
}

func TestCancelAfterSuccessfulProviderCallStillBills(t *testing.T) {
	cctx, cancel := context.WithCancel(ctx)
	p := newSpy(providers.KindGoogle)
	p.fn = func(s string) (string, error) { cancel(); return "ok " + s, nil }
	r := newRig(t, nil, refOf(t, "p1", p))
	_, err := r.svc.TranslateDoc(cctx, skActor, docIn("en", "Fourteen chars"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if u := r.led.Usage(wsA, month, "p1"); u.Chars != 14 || r.meter.plan.Load() != 14 {
		t.Fatalf("the provider charged 14: %+v meter %d", u, r.meter.plan.Load())
	}
}

type cancelLedger struct {
	*store.MemLedger
	cancel context.CancelFunc
}

func (l cancelLedger) Commit(c context.Context, res translation.Reservation, o translation.Outcome) (bool, error) {
	l.cancel()
	return l.MemLedger.Commit(c, res, o)
}

func TestContextCancelledDuringSettleReturnsAnError(t *testing.T) {
	cctx, cancel := context.WithCancel(ctx)
	led := store.NewMemLedger()
	b, err := translation.NewBudget(translation.BudgetDeps{Ledger: cancelLedger{led, cancel}, Clock: r0(),
		Plan: func(context.Context, uuid.UUID) (int64, bool) { return 0, false }})
	if err != nil {
		t.Fatal(err)
	}
	r := newRigB(t, b, led, &meter{}, r0(), nil, refOf(t, "p1", newSpy(providers.KindGoogle)))
	_, err = r.svc.TranslateDoc(cctx, skActor, docIn("en", "Fourteen chars"))
	if !errors.Is(err, context.Canceled) || led.Usage(wsA, month, "p1").Chars != 14 {
		t.Fatalf("err %v usage %+v", err, led.Usage(wsA, month, "p1"))
	}
}

func TestStoredSourceLanguageBeatsTheLocalDetector(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	r.loader.c = translation.Content{Text: english, SourceLang: "de", Version: 1}
	res, err := r.svc.TranslateTarget(ctx, skActor, translation.TargetInput{Kind: "comment", ID: uuid.New(), TargetLang: "en"})
	if err != nil || res.SourceLang != "de" || p.calls() != 1 {
		t.Fatalf("a stored source language must not be overruled by detection: %v %+v", err, res)
	}
}

func TestReusedRequestIDStillRecordsEveryCacheHit(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	for i := 0; i < 3; i++ {
		mustDoc(t, r, sameID("Fourteen chars"))
	}
	if u := r.led.Usage(wsA, month, "p1"); u.CacheHits != 2 || p.calls() != 1 {
		t.Fatalf("usage %+v", u)
	}
}
