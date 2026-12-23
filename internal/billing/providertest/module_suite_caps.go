package providertest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

func unsupported(err error) bool { return errors.Is(err, billing.ErrUnsupported) }

// unadvertised: an operation whose capability flag is false must return ErrUnsupported, never succeed silently.
func unadvertised(p billing.Provider, fx Fixture) error {
	ctx, caps := context.Background(), p.Capabilities()
	if !fx.Checkout {
		if _, err := p.CreateCheckout(ctx, fx.CheckoutIn); !unsupported(err) {
			return fmt.Errorf("CreateCheckout not offered: got %v, want ErrUnsupported", err)
		}
	}
	if !caps.PortalSession {
		if _, err := p.CreatePortal(ctx, fx.PortalIn); !unsupported(err) {
			return fmt.Errorf("CreatePortal without PortalSession: got %v, want ErrUnsupported", err)
		}
	}
	if !caps.InvoiceItems {
		if _, err := p.CreateInvoiceItem(ctx, fx.InvoiceItemIn); !unsupported(err) {
			return fmt.Errorf("CreateInvoiceItem without InvoiceItems: got %v, want ErrUnsupported", err)
		}
	}
	if !caps.ScopedDiscounts {
		if _, err := p.CreateDiscount(ctx, fx.DiscountIn); !unsupported(err) {
			return fmt.Errorf("CreateDiscount without ScopedDiscounts: got %v, want ErrUnsupported", err)
		}
		if err := p.RemoveDiscount(ctx, fx.SubscriptionRef, fx.DiscountRef); !unsupported(err) {
			return fmt.Errorf("RemoveDiscount without ScopedDiscounts: got %v, want ErrUnsupported", err)
		}
	}
	return nil
}

// advertised: an operation the adapter claims (and checkout when the fixture says it is offered) must work with the fixture inputs.
func advertised(p billing.Provider, fx Fixture) error {
	ctx, caps := context.Background(), p.Capabilities()
	if fx.Checkout {
		if u, err := p.CreateCheckout(ctx, fx.CheckoutIn); err != nil || u == "" {
			return fmt.Errorf("CreateCheckout is offered: url %q err %v", u, err)
		}
	}
	if caps.PortalSession {
		if u, err := p.CreatePortal(ctx, fx.PortalIn); err != nil || u == "" {
			return fmt.Errorf("CreatePortal is advertised: url %q err %v", u, err)
		}
	}
	if caps.InvoiceItems {
		if ref, err := p.CreateInvoiceItem(ctx, fx.InvoiceItemIn); err != nil || ref == "" {
			return fmt.Errorf("CreateInvoiceItem is advertised: ref %q err %v", ref, err)
		}
	}
	if caps.ScopedDiscounts {
		ref, err := p.CreateDiscount(ctx, fx.DiscountIn)
		if err != nil || ref == "" {
			return fmt.Errorf("CreateDiscount is advertised: ref %q err %v", ref, err)
		}
		if err := p.RemoveDiscount(ctx, fx.SubscriptionRef, ref); err != nil {
			return fmt.Errorf("RemoveDiscount is advertised: %v", err)
		}
	}
	return nil
}

// cancelled: with a cancelled context every operation that takes one returns the context error and has no side effect.
func cancelled(p billing.Provider, fx Fixture) error {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ops := map[string]func() error{
		"EnsureCustomer":       func() error { _, err := p.EnsureCustomer(ctx, fx.CustomerIn); return err },
		"CreateCheckout":       func() error { _, err := p.CreateCheckout(ctx, fx.CheckoutIn); return err },
		"CreatePortal":         func() error { _, err := p.CreatePortal(ctx, fx.PortalIn); return err },
		"GetSubscription":      func() error { _, err := p.GetSubscription(ctx, fx.SubscriptionRef); return err },
		"SetSeatQuantity":      func() error { return p.SetSeatQuantity(ctx, fx.SeatIn) },
		"SetCancelAtPeriodEnd": func() error { return p.SetCancelAtPeriodEnd(ctx, fx.SubscriptionRef, true) },
		"SetAddonItem":         func() error { _, err := p.SetAddonItem(ctx, fx.AddonIn); return err },
		"CreateInvoiceItem":    func() error { _, err := p.CreateInvoiceItem(ctx, fx.InvoiceItemIn); return err },
		"CreateDiscount":       func() error { _, err := p.CreateDiscount(ctx, fx.DiscountIn); return err },
		"RemoveDiscount":       func() error { return p.RemoveDiscount(ctx, fx.SubscriptionRef, fx.DiscountRef) },
		"ListInvoices":         func() error { _, err := p.ListInvoices(ctx, fx.CustomerRef, time.Time{}); return err },
		"ParseWebhook":         func() error { _, err := p.ParseWebhook(ctx, http.Header{}, []byte("{}")); return err },
	}
	for name, op := range ops {
		if err := op(); !errors.Is(err, context.Canceled) {
			return fmt.Errorf("%s on a cancelled context: got %v, want context.Canceled", name, err)
		}
	}
	return nil
}
