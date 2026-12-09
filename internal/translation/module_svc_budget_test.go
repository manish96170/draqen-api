package translation_test

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

var month = translation.MonthStart(t0)

func TestPlanCapRefusesBeforeAnyProviderCall(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, i64p(30), refOf(t, "p1", p))
	_, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Fourteen chars", "Another fourteen", "A third fourteen"))
	if capOf(t, err) != "plan" || p.calls() != 0 {
		t.Fatalf("err %v calls %d", err, p.calls())
	}
	if len(r.ev.bad) != 1 || r.ev.bad[0].ErrorCode != "cap_plan" || r.led.Usage(wsA, month, "p1").Chars != 0 {
		t.Fatalf("events %+v usage %+v", r.ev.bad, r.led.Usage(wsA, month, "p1"))
	}
}

func TestCacheHitsAreServedWhenCapped(t *testing.T) {
	plan := i64p(100)
	p := newSpy(providers.KindGoogle)
	r := newRig(t, plan, refOf(t, "p1", p))
	mustDoc(t, r, docIn("en", "Fourteen chars"))
	*plan = 1
	res := mustDoc(t, r, docIn("en", "Fourteen chars"))
	if !res.CacheHit || p.calls() != 1 {
		t.Fatalf("capped hit: %+v calls %d", res, p.calls())
	}
	if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Fourteen chars", "A new paragraph")); capOf(t, err) != "plan" {
		t.Fatalf("a miss over the cap must be refused: %v", err)
	}
}

func TestProviderHardCapSkipsToNextProvider(t *testing.T) {
	a, b := newSpy(providers.KindGoogle), newSpy(providers.KindDeepL)
	r := newRig(t, nil, withBudget(refOf(t, "a", a), translation.Provider{MonthlyCap: i64p(10), HardCap: true}), refOf(t, "b", b))
	res := mustDoc(t, r, docIn("en", "Fourteen chars"))
	if res.Provider != "b" || a.calls() != 0 || b.calls() != 1 {
		t.Fatalf("provider %q a=%d b=%d", res.Provider, a.calls(), b.calls())
	}
	only := newRig(t, nil, withBudget(refOf(t, "a", newSpy(providers.KindGoogle)), translation.Provider{MonthlyCap: i64p(10), HardCap: true}))
	_, err := only.svc.TranslateDoc(ctx, skActor, docIn("en", "Fourteen chars"))
	if capOf(t, err) != "provider" || only.ev.bad[0].ErrorCode != "cap_provider" {
		t.Fatalf("err %v events %+v", err, only.ev.bad)
	}
}

func TestSoftProviderCapAndOwnEndpointAreNotRefused(t *testing.T) {
	p := newSpy(providers.KindLibreTranslate)
	r := newRig(t, i64p(5), withBudget(refOf(t, "own", p), translation.Provider{OwnEndpoint: true, MonthlyCap: i64p(1)}))
	res := mustDoc(t, r, docIn("en", "Fourteen chars"))
	if res.BilledChars != 14 || r.led.Usage(wsA, month, "own").Chars != 14 {
		t.Fatalf("own endpoint is metered but outside the plan cap: %+v", res)
	}
}

func TestPlanCapSkipsToOwnEndpointFallback(t *testing.T) {
	a, own := newSpy(providers.KindGoogle), newSpy(providers.KindLibreTranslate)
	r := newRig(t, i64p(5), refOf(t, "a", a), withBudget(refOf(t, "own", own), translation.Provider{OwnEndpoint: true}))
	res := mustDoc(t, r, docIn("en", "Fourteen chars"))
	if res.Provider != "own" || a.calls() != 0 {
		t.Fatalf("provider %q a=%d", res.Provider, a.calls())
	}
}

func TestPrivacySwitchLimitsTheChainToLocalProviders(t *testing.T) {
	ext, loc := newSpy(providers.KindGoogle), newSpy(providers.KindLibreTranslate)
	loc.local = true
	r := newRig(t, nil, refOf(t, "ext", ext), refOf(t, "loc", loc))
	r.ws.set.ExternalAllowed = false
	res := mustDoc(t, r, docIn("en", "Fourteen chars"))
	if res.Provider != "loc" || ext.calls() != 0 {
		t.Fatalf("provider %q ext calls %d", res.Provider, ext.calls())
	}
	only := newRig(t, nil, refOf(t, "ext", ext))
	only.ws.set.ExternalAllowed = false
	_, err := only.svc.TranslateDoc(ctx, skActor, docIn("en", "Fourteen chars"))
	if !errors.Is(err, translation.ErrPrivacyBlocked) || ext.calls() != 0 || only.ev.bad[0].ErrorCode != "privacy_blocked" {
		t.Fatalf("err %v calls %d events %+v", err, ext.calls(), only.ev.bad)
	}
}

func TestCancelReleasesTheReservation(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.block = make(chan struct{})
	r := newRig(t, nil, refOf(t, "p1", p))
	cctx, cancel := context.WithCancel(ctx)
	errc := make(chan error, 1)
	go func() {
		_, err := r.svc.TranslateDoc(cctx, skActor, docIn("en", "Fourteen chars", "Another fourteen"))
		errc <- err
	}()
	for p.calls() == 0 {
		runtime.Gosched()
	}
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a cancelled call must return")
	}
	if u := r.led.Usage(wsA, month, "p1"); u.Chars != 0 || len(r.ev.done)+len(r.ev.bad) != 0 {
		t.Fatalf("usage %+v events %+v %+v", u, r.ev.done, r.ev.bad)
	}
}

func TestConcurrencyIsBoundedAndTotalsAreExact(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.MaxConcurrency = 3
	var texts []string
	for i := 0; i < 30; i++ {
		texts = append(texts, "Paragraph number "+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	res := mustDoc(t, r, docIn("en", texts...))
	if p.maxLive > 3 || res.Segments.Total != 30 || res.Segments.Failed != 0 || p.calls() != 30 {
		t.Fatalf("maxLive %d calls %d %+v", p.maxLive, p.calls(), res.Segments)
	}
	if u := r.led.Usage(wsA, month, "p1"); u.Requests != 1 || u.Chars != int64(res.BilledChars) {
		t.Fatalf("one request, exact chars: %+v vs %d", u, res.BilledChars)
	}
}

func TestParallelCallsKeepTheLedgerExact(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", "Unique text "+string(rune('a'+g)), "Shared text for all")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	u := r.led.Usage(wsA, month, "p1")
	if u.Chars < 16*13+19 || int(u.Requests)+u.CacheHits < 16 {
		t.Fatalf("usage %+v", u)
	}
}
