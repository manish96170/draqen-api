package manual_test

import (
	"context"
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/billing"
	"github.com/manish96170/draqen-api/internal/billing/manual"
	"github.com/manish96170/draqen-api/internal/billing/providertest"
)

func TestManualPassesConformance(t *testing.T) {
	providertest.Run(t, func(*testing.T) billing.Provider { return manual.New() }, providertest.Default())
}

func TestManualNameAndCapabilities(t *testing.T) {
	p := manual.New()
	if p.Name() != "manual" {
		t.Fatalf("name %q", p.Name())
	}
	if c := p.Capabilities(); c.ScopedDiscounts || c.InvoiceItems || c.PortalSession {
		t.Fatalf("manual must advertise no provider features: %+v", c)
	}
}

func TestManualCheckoutAndSubscriptionAreNotOffered(t *testing.T) {
	p, ctx := manual.New(), context.Background()
	if _, err := p.CreateCheckout(ctx, billing.CheckoutInput{PlanKey: "plus"}); !errors.Is(err, billing.ErrUnsupported) {
		t.Fatalf("CreateCheckout: %v", err)
	}
	if _, err := p.GetSubscription(ctx, "s1"); !errors.Is(err, billing.ErrNotFound) {
		t.Fatalf("GetSubscription: %v", err)
	}
	inv, err := p.ListInvoices(ctx, "c1", billing.InvoiceSnapshot{}.CreatedAt)
	if err != nil || inv == nil || len(inv) != 0 {
		t.Fatalf("ListInvoices: %v %v", inv, err)
	}
}

func TestRegisteredUnderItsName(t *testing.T) {
	r := billing.NewRegistry()
	if err := r.Register(manual.New()); err != nil {
		t.Fatal(err)
	}
	if p, err := r.Select(manual.Name); err != nil || p.Name() != "manual" {
		t.Fatalf("select: %v %v", p, err)
	}
}
