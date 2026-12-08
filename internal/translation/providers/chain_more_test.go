package providers_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/fake"
)

func TestChainRetryBudgetCapsCalls(t *testing.T) {
	a, b := fake.Failing(providers.KindGoogle, providers.ErrTransient), fake.Failing(providers.KindDeepL, providers.ErrTransient)
	ch, _ := chainOf(t, providers.ChainConfig{Retries: 5, MaxCalls: 4}, spec{"a", 1, a}, spec{"b", 2, b})
	res, err := ch.Translate(context.Background(), in("x"))
	if a.Calls() != 4 || b.Calls() != 0 || !errors.Is(err, providers.ErrUnavailable) {
		t.Fatalf("calls %d+%d err=%v", a.Calls(), b.Calls(), err)
	}
	if res.Attempts[len(res.Attempts)-1].Skip != providers.SkipBudget {
		t.Fatalf("attempts %+v", res.Attempts)
	}
}

func TestChainBadResponseCountIsTransient(t *testing.T) {
	ch, _ := chainOf(t, cfg0, spec{"a", 1, &shortFake{fake.New(providers.KindGoogle, false)}}, spec{"b", 2, fake.New(providers.KindDeepL, false)})
	res, err := ch.Translate(context.Background(), in("x", "y"))
	if err != nil || res.Served[0] != "b" || res.Attempts[0].Class != providers.ClassTransient {
		t.Fatalf("%v %+v", err, res.Attempts)
	}
}

type shortFake struct{ *fake.Fake }

func TestChainContextCancelStops(t *testing.T) {
	a := fake.Slow(providers.KindGoogle, time.Minute)
	b := fake.New(providers.KindDeepL, false)
	ch, reg := chainOf(t, cfg0, spec{"a", 1, a}, spec{"b", 2, b})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	_, err := ch.Translate(ctx, in("x"))
	if !errors.Is(err, context.Canceled) || b.Calls() != 0 {
		t.Fatalf("err=%v b=%d", err, b.Calls())
	}
	p, _ := reg.Get("a")
	fail(t, p.Breaker, 4)
	if p.Breaker.State() != providers.Closed {
		t.Fatal("a caller cancel must not count against the provider")
	}
}

func TestChainCallTimeoutFallsThrough(t *testing.T) {
	a := fake.Slow(providers.KindGoogle, time.Minute)
	ch, _ := chainOf(t, providers.ChainConfig{CallTimeout: 20 * time.Millisecond, MaxCalls: 5}, spec{"a", 1, a}, spec{"b", 2, fake.New(providers.KindDeepL, false)})
	res, err := ch.Translate(context.Background(), in("x"))
	if err != nil || res.Served[0] != "b" || res.Attempts[0].Class != providers.ClassTransient {
		t.Fatalf("%v %+v", err, res.Attempts)
	}
}

func TestChainEmptyRegistryAndRequest(t *testing.T) {
	ch, _ := chainOf(t, cfg0)
	if _, err := ch.Translate(context.Background(), in("x")); !errors.Is(err, providers.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := ch.Translate(context.Background(), in()); err != nil {
		t.Fatal(err)
	}
}

func (s *shortFake) Translate(ctx context.Context, r providers.Request) (providers.Response, error) {
	resp, err := s.Fake.Translate(ctx, r)
	resp.Segments = resp.Segments[:1]
	return resp, err
}
