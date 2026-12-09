package translation_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/store"
)

type downCache struct{ translation.CacheStore }

func (downCache) GetMany(context.Context, uuid.UUID, [][32]byte, int) (map[[32]byte]translation.CacheEntry, error) {
	return nil, errors.New("cache down")
}

func (downCache) Put(context.Context, uuid.UUID, []translation.CacheEntry) error {
	return errors.New("cache down")
}

type downLedger struct{ *store.MemLedger }

func (downLedger) Reserve(context.Context, translation.ReserveRequest) (translation.Reservation, error) {
	return translation.Reservation{}, errors.New("ledger down: SECRET-TEXT")
}

func TestBrokenCacheIsAMissNotAnError(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	b, led, m, clk := newBudget(t, nil)
	r := newRigB(t, b, led, m, clk, downCache{}, refOf(t, "p1", p))
	res := mustDoc(t, r, docIn("en", "Hello there friend"))
	if res.Segments.Failed != 0 || r.svc.Degraded() != 2 {
		t.Fatalf("%+v degraded %d", res.Segments, r.svc.Degraded())
	}
}

func TestLedgerFailureFailsTheCallWithoutLeakingText(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	led := store.NewMemLedger()
	b, err := translation.NewBudget(translation.BudgetDeps{Ledger: downLedger{led}, Clock: r0(), Plan: func(context.Context, uuid.UUID) (int64, bool) { return 0, false }})
	if err != nil {
		t.Fatal(err)
	}
	r := newRigB(t, b, led, &meter{}, r0(), nil, refOf(t, "p1", p))
	_, err = r.svc.TranslateDoc(ctx, skActor, docIn("en", "Hello there friend"))
	if err == nil || p.calls() != 0 || errors.Is(err, translation.ErrProviderUnavail) {
		t.Fatalf("err %v calls %d", err, p.calls())
	}
}

func TestEventFailureNeverFailsTheTranslation(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ev.err = errors.New("outbox down")
	mustDoc(t, r, docIn("en", "Hello there friend"))
	if r.svc.EventErrors() != 1 {
		t.Fatalf("event errors %d", r.svc.EventErrors())
	}
}

func TestAdapterPanicBecomesAFailedBlockAndSettles(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.panicOn = "boom"
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.MaxConcurrency = 1
	res := mustDoc(t, r, docIn("en", "fine here", "boom here"))
	if res.Segments.Failed != 1 || textsOf(t, res.Doc)[1] != "boom here" || r.led.Usage(wsA, month, "p1").Chars != 9 {
		t.Fatalf("%+v %q %+v", res.Segments, textsOf(t, res.Doc), r.led.Usage(wsA, month, "p1"))
	}
}

func TestDamagedTranslationIsFlaggedAndNotRetriedFromCache(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.fn = func(s string) (string, error) { return " ", nil }
	r := newRig(t, nil, refOf(t, "p1", p))
	res := mustDoc(t, r, docIn("en", "Hello there friend"))
	calls := p.calls()
	if res.Segments.Failed != 1 || textsOf(t, res.Doc)[0] != "Hello there friend" || calls < 1 {
		t.Fatalf("%+v calls %d", res.Segments, calls)
	}
	res = mustDoc(t, r, docIn("en", "Hello there friend"))
	if res.Segments.Failed != 1 || p.calls() != calls || res.BilledChars != 0 {
		t.Fatalf("RULE-15: the marker must stop the retry: calls %d -> %d", calls, p.calls())
	}
}

func TestCacheOffReadsAndWritesNothing(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.CacheIdleDays = 0
	mustDoc(t, r, docIn("en", "Hello there friend"))
	mustDoc(t, r, docIn("en", "Hello there friend"))
	if p.calls() != 2 {
		t.Fatalf("calls %d", p.calls())
	}
}

func TestNoUserTextInErrorsOrEvents(t *testing.T) {
	secret := "CONFIDENTIAL-ROADMAP"
	p := newSpy(providers.KindGoogle)
	p.fn = func(s string) (string, error) { return "", providers.ErrQuota }
	r := newRig(t, nil, refOf(t, "p1", p))
	_, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", secret+" for next year"))
	var ae *apperr.Error
	if err == nil || errors.As(err, &ae) || strings.Contains(err.Error(), secret) {
		t.Fatalf("err %v", err)
	}
	if r.ev.bad[0].ErrorCode != "quota" || strings.Contains(r.ev.bad[0].TargetID+r.ev.bad[0].Provider, secret) {
		t.Fatalf("events %+v", r.ev.bad)
	}
}
