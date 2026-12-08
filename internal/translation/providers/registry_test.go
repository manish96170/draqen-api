package providers_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/translation/providers"
	"github.com/manish96170/draqen-api/internal/translation/providers/fake"
)

func newReg() *providers.Registry {
	return providers.NewRegistry(clock.Fake(t0), providers.DefaultBreakerConfig())
}

func TestRegistryOrderIsPriorityThenRegistration(t *testing.T) {
	r := newReg()
	for _, e := range []struct {
		n string
		p int
	}{{"c", 2}, {"a", 1}, {"d", 2}, {"b", 1}, {"z", 0}} {
		if err := r.Register(e.n, e.p, fake.New(providers.KindGoogle, false)); err != nil {
			t.Fatal(err)
		}
	}
	var got string
	for _, p := range r.List() {
		got += p.Name
	}
	if got != "zabcd" {
		t.Fatalf("order %q", got)
	}
}

func TestRegistryValidation(t *testing.T) {
	r := newReg()
	good := fake.New(providers.KindDeepL, false)
	if err := r.Register("ok", 0, good); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		prio int
		t    providers.Translator
		want error
	}{
		{"ok", 1, good, providers.ErrDuplicate},
		{"", 1, good, providers.ErrBadName},
		{"Bad Name", 1, good, providers.ErrBadName},
		{"x", -1, good, providers.ErrBadEntry},
		{"x", 1, nil, providers.ErrBadEntry},
		{"x", 1, fake.New("nope", false), providers.ErrBadEntry},
	}
	for _, c := range cases {
		if err := r.Register(c.name, c.prio, c.t); !errors.Is(err, c.want) {
			t.Errorf("%q: got %v want %v", c.name, err, c.want)
		}
	}
	if len(r.List()) != 1 {
		t.Fatal("failed registrations must not add entries")
	}
}

func TestRegistryRemoveGetAndFreshBreaker(t *testing.T) {
	r := newReg()
	_ = r.Register("a", 0, fake.New(providers.KindDeepL, false))
	p, ok := r.Get("a")
	if !ok || p.Kind != providers.KindDeepL {
		t.Fatal("get")
	}
	fail(t, p.Breaker, 5)
	if err := r.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove("a"); !errors.Is(err, providers.ErrNotFound) {
		t.Fatal(err)
	}
	_ = r.Register("a", 0, fake.New(providers.KindDeepL, false))
	p, _ = r.Get("a")
	if p.Breaker.State() != providers.Closed {
		t.Fatal("re-registered provider starts closed")
	}
}

func TestRegistryConcurrent(t *testing.T) {
	r := newReg()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				n := fmt.Sprintf("p%d-%d", g, i)
				_ = r.Register(n, i%3, fake.New(providers.KindGoogle, false))
				_ = r.List()
				_, _ = r.Get(n)
				if i%2 == 0 {
					_ = r.Remove(n)
				}
			}
		}(g)
	}
	wg.Wait()
	if got := len(r.List()); got != 8*50 {
		t.Fatalf("got %d entries", got)
	}
}
