// Package providertest is the shared conformance suite every billing.Provider adapter (manual, stripe, ...) must pass.
package providertest

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

// Run executes the suite against fresh providers from newProvider.
func Run(t *testing.T, newProvider func(t *testing.T) billing.Provider) {
	t.Helper()
	t.Run("identity", func(t *testing.T) { identity(t, newProvider(t)) })
	t.Run("customer", func(t *testing.T) { customer(t, newProvider(t)) })
	t.Run("capability-gated", func(t *testing.T) { gated(t, newProvider(t)) })
	t.Run("inputs", func(t *testing.T) { inputs(t, newProvider(t)) })
	t.Run("addon", func(t *testing.T) { addon(t, newProvider(t)) })
	t.Run("webhook", func(t *testing.T) { webhook(t, newProvider(t)) })
	t.Run("cancelled-context", func(t *testing.T) { cancelled(t, newProvider(t)) })
}

func identity(t *testing.T, p billing.Provider) {
	first, again := p.Name(), p.Name()
	if first == "" || first != again {
		t.Fatalf("Name must be a stable non-empty string, got %q then %q", first, again)
	}
	caps := p.Capabilities()
	if caps != p.Capabilities() {
		t.Fatal("Capabilities must be stable")
	}
}

func customer(t *testing.T, p billing.Provider) {
	ctx := context.Background()
	a, err := p.EnsureCustomer(ctx, billing.CustomerInput{WorkspaceID: "ws-1", Name: "Acme", Email: "owner@example.test"})
	if err != nil || a.Ref == "" {
		t.Fatalf("EnsureCustomer: ref %q err %v", a.Ref, err)
	}
	b, err := p.EnsureCustomer(ctx, billing.CustomerInput{WorkspaceID: "ws-1", Name: "Acme", Email: "owner@example.test"})
	if err != nil || b != a {
		t.Fatalf("EnsureCustomer must be idempotent per workspace: %v vs %v (%v)", a, b, err)
	}
	c, err := p.EnsureCustomer(ctx, billing.CustomerInput{WorkspaceID: "ws-2"})
	if err != nil || c.Ref == a.Ref {
		t.Fatalf("workspaces must not share a customer: %v %v (%v)", a, c, err)
	}
	if _, err := p.EnsureCustomer(ctx, billing.CustomerInput{}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("empty workspace id: got %v, want ErrInvalidInput", err)
	}
}

// gated: an operation whose capability flag is false must return ErrUnsupported, never succeed silently.
func gated(t *testing.T, p billing.Provider) {
	ctx, caps := context.Background(), p.Capabilities()
	if !caps.PortalSession {
		if _, err := p.CreatePortal(ctx, billing.PortalInput{CustomerRef: "c1"}); !errors.Is(err, billing.ErrUnsupported) {
			t.Fatalf("CreatePortal without PortalSession: got %v, want ErrUnsupported", err)
		}
	}
	if !caps.InvoiceItems {
		if _, err := p.CreateInvoiceItem(ctx, billing.InvoiceItemInput{CustomerRef: "c1", IdempotencyKey: "k"}); !errors.Is(err, billing.ErrUnsupported) {
			t.Fatalf("CreateInvoiceItem without InvoiceItems: got %v, want ErrUnsupported", err)
		}
	}
	if !caps.ScopedDiscounts {
		if _, err := p.CreateDiscount(ctx, billing.DiscountInput{SubscriptionRef: "s1", Kind: "percent", PercentOff: 10, IdempotencyKey: "k"}); !errors.Is(err, billing.ErrUnsupported) {
			t.Fatalf("CreateDiscount without ScopedDiscounts: got %v, want ErrUnsupported", err)
		}
		if err := p.RemoveDiscount(ctx, "s1", "d1"); !errors.Is(err, billing.ErrUnsupported) {
			t.Fatalf("RemoveDiscount without ScopedDiscounts: got %v, want ErrUnsupported", err)
		}
	}
}

func inputs(t *testing.T, p billing.Provider) {
	ctx := context.Background()
	if err := p.SetSeatQuantity(ctx, billing.SeatUpdate{SubscriptionRef: "s1", Quantity: -1, IdempotencyKey: "k"}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("negative seat quantity: got %v, want ErrInvalidInput", err)
	}
	if err := p.SetSeatQuantity(ctx, billing.SeatUpdate{Quantity: 3, IdempotencyKey: "k"}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("empty subscription ref: got %v, want ErrInvalidInput", err)
	}
	if _, err := p.ListInvoices(ctx, "", time.Time{}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("ListInvoices with empty customer: got %v, want ErrInvalidInput", err)
	}
	if _, err := p.GetSubscription(ctx, ""); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("GetSubscription with empty ref: got %v, want ErrInvalidInput", err)
	}
}

func addon(t *testing.T, p billing.Provider) {
	ctx := context.Background()
	in := billing.AddonItemInput{SubscriptionRef: "s1", AddonKey: "docs_collab", Enabled: true, IdempotencyKey: "k1"}
	a, err := p.SetAddonItem(ctx, in)
	if err != nil || a == "" {
		t.Fatalf("SetAddonItem enable: ref %q err %v", a, err)
	}
	b, err := p.SetAddonItem(ctx, in)
	if err != nil || b != a {
		t.Fatalf("SetAddonItem must be idempotent for the same key: %q vs %q (%v)", a, b, err)
	}
	in.Enabled = false
	if _, err := p.SetAddonItem(ctx, in); err != nil {
		t.Fatalf("SetAddonItem disable: %v", err)
	}
	if _, err := p.SetAddonItem(ctx, billing.AddonItemInput{SubscriptionRef: "s1"}); !errors.Is(err, billing.ErrInvalidInput) {
		t.Fatalf("SetAddonItem without addon key: got %v, want ErrInvalidInput", err)
	}
}

// webhook: an unsigned or empty body must never yield events (an unverified body is not trusted).
func webhook(t *testing.T, p billing.Provider) {
	for _, body := range [][]byte{nil, []byte("{}"), []byte(`{"id":"evt_1","type":"customer.subscription.updated"}`)} {
		ev, err := p.ParseWebhook(context.Background(), http.Header{}, body)
		if err == nil && len(ev) > 0 {
			t.Fatalf("unsigned body %q produced %d events", body, len(ev))
		}
	}
}

// cancelled: no operation may succeed on a cancelled context.
func cancelled(t *testing.T, p billing.Provider) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.EnsureCustomer(ctx, billing.CustomerInput{WorkspaceID: "ws-1"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("EnsureCustomer on cancelled ctx: got %v", err)
	}
	if err := p.SetSeatQuantity(ctx, billing.SeatUpdate{SubscriptionRef: "s1", Quantity: 1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("SetSeatQuantity on cancelled ctx: got %v", err)
	}
	if _, err := p.ParseWebhook(ctx, http.Header{}, []byte("{}")); err == nil {
		t.Fatal("ParseWebhook on cancelled ctx must fail")
	}
}
