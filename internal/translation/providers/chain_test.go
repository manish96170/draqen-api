package providers_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/fake"
)

type spec struct {
	name string
	prio int
	f    providers.Translator
}

func chainOf(t *testing.T, cfg providers.ChainConfig, specs ...spec) (*providers.Chain, *providers.Registry) {
	t.Helper()
	r := newReg()
	for _, s := range specs {
		if err := r.Register(s.name, s.prio, s.f); err != nil {
			t.Fatal(err)
		}
	}
	return providers.NewChain(r, cfg), r
}

func in(segs ...string) providers.Input {
	return providers.Input{Request: providers.Request{Segments: segs, Source: "en", Target: "es"}, Policy: providers.Policy{ExternalAllowed: true}}
}

var cfg0 = providers.ChainConfig{Retries: 0, MaxCalls: 10}

func TestChainFallbackOrderAndServed(t *testing.T) {
	a := fake.Failing(providers.KindGoogle, providers.ErrTransient)
	b := fake.Failing(providers.KindDeepL, providers.ErrQuota)
	c, d := fake.New(providers.KindAWSTranslate, false), fake.New(providers.KindBedrock, false)
	ch, _ := chainOf(t, cfg0, spec{"d", 9, d}, spec{"b", 2, b}, spec{"a", 1, a}, spec{"c", 3, c})
	res, err := ch.Translate(context.Background(), in("x", "y"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Segments[0] != "[es] x" || res.Served[0] != "c" || res.Served[1] != "c" || res.Billed["c"] != 2 {
		t.Fatalf("%+v", res)
	}
	if a.Calls() != 1 || b.Calls() != 1 || c.Calls() != 1 || d.Calls() != 0 {
		t.Fatalf("calls %d %d %d %d", a.Calls(), b.Calls(), c.Calls(), d.Calls())
	}
}

func TestChainEveryErrorClassFallsThrough(t *testing.T) {
	for _, e := range []error{providers.ErrQuota, providers.ErrAuth, providers.ErrBadLang, providers.ErrTooLarge, providers.ErrUnsupported, providers.ErrTransient} {
		ch, _ := chainOf(t, cfg0, spec{"a", 1, fake.Failing(providers.KindGoogle, e)}, spec{"b", 2, fake.New(providers.KindDeepL, false)})
		res, err := ch.Translate(context.Background(), in("x"))
		if err != nil || res.Served[0] != "b" {
			t.Errorf("%v: %v %v", e, err, res.Served)
		}
		if got := res.Attempts[0].Class; got != providers.Classify(e) {
			t.Errorf("%v: attempt class %d", e, got)
		}
	}
}

func TestChainRetriesTransientThenSucceeds(t *testing.T) {
	a := fake.Flaky(providers.KindGoogle, 2)
	ch, _ := chainOf(t, providers.ChainConfig{Retries: 2, MaxCalls: 10}, spec{"a", 1, a}, spec{"b", 2, fake.New(providers.KindDeepL, false)})
	res, err := ch.Translate(context.Background(), in("x"))
	if err != nil || res.Served[0] != "a" || a.Calls() != 3 {
		t.Fatalf("%v %v calls=%d", err, res.Served, a.Calls())
	}
}

func TestChainNoRetryOnPermanentClass(t *testing.T) {
	a := fake.Failing(providers.KindGoogle, providers.ErrAuth)
	ch, _ := chainOf(t, providers.ChainConfig{Retries: 3, MaxCalls: 10}, spec{"a", 1, a})
	_, err := ch.Translate(context.Background(), in("x"))
	if a.Calls() != 1 || !errors.Is(err, providers.ErrUnavailable) {
		t.Fatalf("calls=%d err=%v", a.Calls(), err)
	}
}

func TestChainPartialSegmentsRetriedOnNext(t *testing.T) {
	a := fake.New(providers.KindGoogle, false)
	a.SegErrs = map[int]error{1: providers.ErrTransient}
	b := fake.New(providers.KindDeepL, false)
	ch, _ := chainOf(t, cfg0, spec{"a", 1, a}, spec{"b", 2, b})
	res, err := ch.Translate(context.Background(), in("x", "y", "z"))
	if err != nil || res.Served[0] != "a" || res.Served[1] != "b" || res.Served[2] != "a" {
		t.Fatalf("%v %v", err, res.Served)
	}
	if seen := b.Seen(); len(seen) != 1 || len(seen[0]) != 1 || seen[0][0] != "y" {
		t.Fatalf("only the failed segment goes on: %v", seen)
	}
}

func TestChainPartialWhenLastAlsoFails(t *testing.T) {
	a := fake.New(providers.KindGoogle, false)
	a.SegErrs = map[int]error{0: providers.ErrBadLang}
	ch, _ := chainOf(t, cfg0, spec{"a", 1, a})
	res, err := ch.Translate(context.Background(), in("x", "y"))
	if !errors.Is(err, providers.ErrPartial) || res.Errs[0] == nil || res.Errs[1] != nil {
		t.Fatalf("%v %v", err, res.Errs)
	}
}

func TestChainBreakerSkipsOpenProvider(t *testing.T) {
	a := fake.Failing(providers.KindGoogle, providers.ErrTransient)
	ch, reg := chainOf(t, cfg0, spec{"a", 1, a}, spec{"b", 2, fake.New(providers.KindDeepL, false)})
	for i := 0; i < 5; i++ {
		_, _ = ch.Translate(context.Background(), in("x"))
	}
	p, _ := reg.Get("a")
	if p.Breaker.State() != providers.Open {
		t.Fatal("five transient failures must open")
	}
	res, err := ch.Translate(context.Background(), in("x"))
	if err != nil || a.Calls() != 5 || res.Attempts[0].Skip != providers.SkipCircuit {
		t.Fatalf("calls=%d %v %+v", a.Calls(), err, res.Attempts)
	}
}
