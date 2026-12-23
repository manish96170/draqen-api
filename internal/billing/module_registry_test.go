package billing_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/billing/manual"
)

type named struct {
	billing.Provider
	name string
}

func (n named) Name() string { return n.name }

func TestSelectFailsClosed(t *testing.T) {
	r := billing.NewRegistry()
	for _, name := range []string{"", "stripe", "Manual"} {
		if p, err := r.Select(name); p != nil || !errors.Is(err, billing.ErrUnknownProvider) {
			t.Fatalf("Select(%q) = %v, %v; want ErrUnknownProvider", name, p, err)
		}
	}
	if err := r.Register(manual.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Select("Manual"); !errors.Is(err, billing.ErrUnknownProvider) {
		t.Fatalf("selection is exact, got %v", err)
	}
	if _, err := r.Select("stripe"); !errors.Is(err, billing.ErrUnknownProvider) {
		t.Fatalf("unregistered name must not fall back: %v", err)
	}
}

func TestRegisterRejectsBadProviders(t *testing.T) {
	r := billing.NewRegistry()
	if err := r.Register(nil); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("nil: %v", err)
	}
	if err := r.Register(named{name: ""}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("empty name: %v", err)
	}
	if err := r.Register(manual.New()); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(manual.New()); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("duplicate: %v", err)
	}
	if got := r.Names(); len(got) != 1 || got[0] != "manual" {
		t.Fatalf("names %v", got)
	}
}
