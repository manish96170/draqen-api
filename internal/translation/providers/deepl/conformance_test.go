package deepl_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/fake"
)

var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)

func chain(t *testing.T, lt providers.Translator, others ...providers.Translator) *providers.Chain {
	t.Helper()
	reg := providers.NewRegistry(clock.Fake(t0), providers.BreakerConfig{Threshold: 2, OpenFor: time.Minute, MaxProbes: 1, CloseAfter: 1})
	if err := reg.Register("dl", 1, lt); err != nil {
		t.Fatal(err)
	}
	for i, o := range others {
		if err := reg.Register("other"+string(rune('a'+i)), 2+i, o); err != nil {
			t.Fatal(err)
		}
	}
	return providers.NewChain(reg, providers.ChainConfig{MaxCalls: 6})
}

func in(external bool, segs ...string) providers.Input {
	return providers.Input{Request: providers.Request{Segments: segs, Source: "en", Target: "de", Markup: providers.MarkupXML},
		Policy: providers.Policy{ExternalAllowed: external}}
}

func TestChainServedByAdapter(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	res, err := chain(t, a).Translate(t.Context(), in(true, "one", "two"))
	if err != nil || res.Served[0] != "dl" || res.Segments[1] != "[DE] two" || res.Billed["dl"] != 6 || len(d.calls()) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestChainPrivacyBlocksExternalDeepL(t *testing.T) {
	a, d := newRig(t, echoTranslate, nil)
	_, err := chain(t, a).Translate(t.Context(), in(false, "x"))
	if err == nil || len(d.calls()) != 0 {
		t.Fatalf("an external provider received text with external providers off: %v", err)
	}
}

func TestChainFallbackAndBreakerOpens(t *testing.T) {
	var hits atomic.Int32
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { hits.Add(1); reply(w, 503, `{}`) }, nil)
	backup := fake.New(providers.KindLibreTranslate, false)
	ch := chain(t, a, backup)
	for i := 0; i < 4; i++ {
		res, err := ch.Translate(t.Context(), in(true, "x"))
		if err != nil || res.Served[0] != "othera" {
			t.Fatalf("%d: %+v %v", i, res, err)
		}
	}
	if hits.Load() != 2 {
		t.Fatalf("server hit %d times: the circuit must open after the threshold of 2", hits.Load())
	}
}

func TestChainPermanentErrorDoesNotOpenCircuit(t *testing.T) {
	var hits atomic.Int32
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { hits.Add(1); reply(w, 403, `{}`) }, nil)
	ch := chain(t, a, fake.New(providers.KindLibreTranslate, false))
	for i := 0; i < 4; i++ {
		if _, err := ch.Translate(t.Context(), in(true, "x")); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 4 {
		t.Fatalf("hits %d: auth errors must not count toward the breaker", hits.Load())
	}
}

func TestChainCancelSettlesAndIsNeutral(t *testing.T) {
	stuck := make(chan struct{})
	a, _ := newRig(t, func(w http.ResponseWriter, r *http.Request, _ call) {
		select {
		case <-r.Context().Done():
		case <-stuck:
		}
	}, nil)
	t.Cleanup(func() { close(stuck) })
	ch := chain(t, a)
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
		_, err := ch.Translate(ctx, in(true, "x"))
		cancel()
		if err == nil {
			t.Fatal("expected an error")
		}
	}
}

func TestChainQuotaFallsThroughWithoutBreaker(t *testing.T) {
	var hits atomic.Int32
	a, _ := newRig(t, func(w http.ResponseWriter, _ *http.Request, _ call) { hits.Add(1); reply(w, 456, `{}`) }, nil)
	ch := chain(t, a, fake.New(providers.KindLibreTranslate, true))
	for i := 0; i < 3; i++ {
		res, err := ch.Translate(t.Context(), in(true, "x"))
		if err != nil || res.Served[0] != "othera" || res.Attempts[0].Class != providers.ClassQuota {
			t.Fatalf("%+v %v", res, err)
		}
	}
	if hits.Load() != 3 {
		t.Fatalf("hits %d", hits.Load())
	}
}
