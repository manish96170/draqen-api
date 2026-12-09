package translation_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation"
	"github.com/manish96170/draqen-api/internal/translation/providers"
)

func docIn(src string, texts ...string) translation.DocInput {
	return translation.DocInput{Doc: docOf(texts...), SourceLang: src, TargetLang: "es", RequestID: uuid.NewString(), TargetID: "tid-1"}
}

func mustDoc(t *testing.T, r *rig, in translation.DocInput) translation.Result {
	t.Helper()
	res, err := r.svc.TranslateDoc(ctx, skActor, in)
	if err != nil {
		t.Fatalf("TranslateDoc: %v", err)
	}
	return res
}

func TestEndToEndTranslatesMetersAndEmits(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	res := mustDoc(t, r, docIn("en", "Hello world, nice day", "Second paragraph here"))
	got := textsOf(t, res.Doc)
	if got[0] != "[es] Hello world, nice day" || got[1] != "[es] Second paragraph here" {
		t.Fatalf("texts %q", got)
	}
	if res.Provider != "p1" || res.SourceLang != "en" || res.TargetLang != "es" || res.CacheHit || !res.GlossaryApplied || res.Segments.Total != 2 {
		t.Fatalf("result %+v", res)
	}
	if res.BilledChars != 21+21 || r.meter.plan.Load() != 42 {
		t.Fatalf("billed %d meter %d", res.BilledChars, r.meter.plan.Load())
	}
	if len(r.ev.done) != 1 || r.ev.done[0].Chars != 42 || r.ev.done[0].TargetType != "reply_preview" || len(r.ev.bad) != 0 {
		t.Fatalf("events %+v %+v", r.ev.done, r.ev.bad)
	}
	if k := r.ev.done[0].IdempotencyKey; !strings.HasPrefix(k, "tr:tid-1:es:") || len(k) != len("tr:tid-1:es:")+16 {
		t.Fatalf("idempotency key %q", k)
	}
	if u := r.led.Usage(wsA, translation.MonthStart(t0), "p1"); u.Chars != 42 || u.Requests != 1 {
		t.Fatalf("usage %+v", u)
	}
}

func TestPerSegmentCacheServesHitsAndSendsMisses(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	mustDoc(t, r, docIn("en", "Alpha text here", "Beta text here"))
	res := mustDoc(t, r, docIn("en", "Alpha text here", "Gamma text here"))
	if res.Segments.Cached != 1 || res.CacheHit || p.calls() != 3 || p.texts()[2] != "Gamma text here" {
		t.Fatalf("partial hit: %+v texts %q", res.Segments, p.texts())
	}
	res = mustDoc(t, r, docIn("en", "Alpha text here", "Gamma text here"))
	if !res.CacheHit || res.BilledChars != 0 || p.calls() != 3 {
		t.Fatalf("full hit: %+v calls %d", res, p.calls())
	}
	last := r.ev.done[len(r.ev.done)-1]
	if !last.CacheHit || last.Chars != 0 {
		t.Fatalf("event %+v", last)
	}
	if u := r.led.Usage(wsA, translation.MonthStart(t0), "p1"); u.CacheHits != 3 {
		t.Fatalf("cache hits in usage %+v", u)
	}
}

func TestIdenticalBlocksAreSentOnce(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	r := newRig(t, nil, refOf(t, "p1", p))
	res := mustDoc(t, r, docIn("en", "Same text here", "Same text here", "Same text here"))
	if p.calls() != 1 || res.Segments.Total != 3 || res.BilledChars != 14 {
		t.Fatalf("calls %d result %+v", p.calls(), res)
	}
	for _, s := range textsOf(t, res.Doc) {
		if s != "[es] Same text here" {
			t.Fatalf("copy %q", s)
		}
	}
}

func TestPartialFailureKeepsOriginalOfTheFailedBlock(t *testing.T) {
	p := newSpy(providers.KindGoogle)
	p.fn = func(s string) (string, error) {
		if strings.Contains(s, "bad") {
			return "", providers.ErrTransient
		}
		return "ok " + s, nil
	}
	r := newRig(t, nil, refOf(t, "p1", p))
	r.ws.set.MaxConcurrency = 1
	res := mustDoc(t, r, docIn("en", "good one", "bad one", "good two"))
	got := textsOf(t, res.Doc)
	if got[0] != "ok good one" || got[1] != "bad one" || got[2] != "ok good two" {
		t.Fatalf("texts %q", got)
	}
	if res.Segments.Failed != 1 || res.GlossaryApplied || res.BilledChars != 16 || len(r.ev.done) != 1 {
		t.Fatalf("result %+v events %+v", res, r.ev)
	}
}

func TestFallbackToNextProviderAndAuthMarksProviderDown(t *testing.T) {
	a := newSpy(providers.KindGoogle)
	a.fn = func(string) (string, error) { return "", providers.ErrAuth }
	b := newSpy(providers.KindDeepL)
	r := newRig(t, nil, refOf(t, "a", a), refOf(t, "b", b))
	r.ws.set.MaxConcurrency = 1
	res := mustDoc(t, r, docIn("en", "one two", "three four", "five six"))
	if res.Provider != "b" || res.Segments.Failed != 0 || a.calls() != 1 || b.calls() != 3 {
		t.Fatalf("provider %q a=%d b=%d %+v", res.Provider, a.calls(), b.calls(), res.Segments)
	}
}

func TestAllProvidersFailGivesUnavailableWithoutLeakingText(t *testing.T) {
	secret := "SECRET-PAYLOAD-xyz"
	a := newSpy(providers.KindGoogle)
	a.fn = func(s string) (string, error) { return "", errors.New("upstream said: " + s) }
	r := newRig(t, nil, refOf(t, "a", a))
	_, err := r.svc.TranslateDoc(ctx, skActor, docIn("en", secret+" is here"))
	if !errors.Is(err, translation.ErrProviderUnavail) || strings.Contains(err.Error(), secret) {
		t.Fatalf("err %v", err)
	}
	if len(r.ev.bad) != 1 || r.ev.bad[0].ErrorCode != "provider_error" || len(r.ev.done) != 0 {
		t.Fatalf("events %+v", r.ev)
	}
	if u := r.led.Usage(wsA, translation.MonthStart(t0), "a"); u.Chars != 0 || u.Failures != 1 {
		t.Fatalf("released reservation: %+v", u)
	}
}
