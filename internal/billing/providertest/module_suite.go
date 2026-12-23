// Package providertest is the shared conformance suite every billing.Provider adapter (manual, stripe, ...) must pass.
//
// Rules it enforces: a capability the adapter does not advertise returns ErrUnsupported; one it advertises must not; bad input returns
// ErrInvalidInput before any traffic; with a cancelled context every operation returns the context error and has no side effect
// (F25 2.3 is silent on this, so this is the rule); an unverified webhook body never yields events.
package providertest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

// Fixture supplies minimal valid inputs for the adapter under test. Checkout says whether the adapter offers hosted checkout (there is
// no capability flag for it).
type Fixture struct {
	Checkout                     bool
	CustomerIn                   billing.CustomerInput
	CheckoutIn                   billing.CheckoutInput
	PortalIn                     billing.PortalInput
	SeatIn                       billing.SeatUpdate
	AddonIn                      billing.AddonItemInput
	InvoiceItemIn                billing.InvoiceItemInput
	DiscountIn                   billing.DiscountInput
	SubscriptionRef, CustomerRef string
	DiscountRef                  string
}

// Default is a fixture of plain valid values; an adapter whose provider validates references supplies its own.
func Default() Fixture {
	return Fixture{
		CustomerIn:      billing.CustomerInput{WorkspaceID: "ws-1", Name: "Acme", Email: "owner@example.test"},
		CheckoutIn:      billing.CheckoutInput{WorkspaceID: "ws-1", CustomerRef: "c1", PlanKey: "plus", Interval: "month", Seats: 3, SuccessURL: "https://app.example.test/ok", CancelURL: "https://app.example.test/no", IdempotencyKey: "k"},
		PortalIn:        billing.PortalInput{CustomerRef: "c1", ReturnURL: "https://app.example.test/billing"},
		SeatIn:          billing.SeatUpdate{SubscriptionRef: "s1", Quantity: 3, IdempotencyKey: "k"},
		AddonIn:         billing.AddonItemInput{SubscriptionRef: "s1", AddonKey: "docs_collab", Enabled: true, IdempotencyKey: "k1"},
		InvoiceItemIn:   billing.InvoiceItemInput{CustomerRef: "c1", Currency: "usd", Description: "true-up", AmountCents: 100, IdempotencyKey: "k"},
		DiscountIn:      billing.DiscountInput{SubscriptionRef: "s1", Kind: "percent", PercentOff: 10, IdempotencyKey: "k"},
		SubscriptionRef: "s1", CustomerRef: "c1", DiscountRef: "d1",
	}
}

type check func(billing.Provider, Fixture) error

// Run executes the suite against fresh providers from newProvider.
func Run(t *testing.T, newProvider func(t *testing.T) billing.Provider, fx Fixture) {
	t.Helper()
	for _, c := range []struct {
		name string
		fn   check
	}{
		{"identity", identity}, {"customer", customer}, {"unadvertised-unsupported", unadvertised}, {"advertised-supported", advertised},
		{"inputs", inputs}, {"addon", addon}, {"webhook", webhook}, {"cancelled-context", cancelled},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := c.fn(newProvider(t), fx); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func identity(p billing.Provider, _ Fixture) error {
	first, again := p.Name(), p.Name()
	if first == "" || first != again {
		return fmt.Errorf("provider name must be a stable non-empty string, got %q then %q", first, again)
	}
	caps, capsAgain := p.Capabilities(), p.Capabilities()
	if caps != capsAgain {
		return errors.New("capabilities must be stable")
	}
	return nil
}

func customer(p billing.Provider, fx Fixture) error {
	ctx := context.Background()
	a, err := p.EnsureCustomer(ctx, fx.CustomerIn)
	if err != nil || a.Ref == "" {
		return fmt.Errorf("EnsureCustomer: ref %q err %v", a.Ref, err)
	}
	if b, err := p.EnsureCustomer(ctx, fx.CustomerIn); err != nil || b != a {
		return fmt.Errorf("EnsureCustomer must be idempotent per workspace: %v vs %v (%v)", a, b, err)
	}
	other := fx.CustomerIn
	other.WorkspaceID += "-other"
	if c, err := p.EnsureCustomer(ctx, other); err != nil || c.Ref == a.Ref {
		return fmt.Errorf("workspaces must not share a customer: %v %v (%v)", a, c, err)
	}
	if _, err := p.EnsureCustomer(ctx, billing.CustomerInput{}); !errors.Is(err, billing.ErrInvalidInput) {
		return fmt.Errorf("empty workspace id: got %v, want ErrInvalidInput", err)
	}
	return nil
}

func inputs(p billing.Provider, fx Fixture) error {
	ctx := context.Background()
	bad := fx.SeatIn
	bad.Quantity = -1
	if err := p.SetSeatQuantity(ctx, bad); !errors.Is(err, billing.ErrInvalidInput) {
		return fmt.Errorf("negative seat quantity: got %v, want ErrInvalidInput", err)
	}
	bad = fx.SeatIn
	bad.SubscriptionRef = ""
	if err := p.SetSeatQuantity(ctx, bad); !errors.Is(err, billing.ErrInvalidInput) {
		return fmt.Errorf("empty subscription ref: got %v, want ErrInvalidInput", err)
	}
	if _, err := p.ListInvoices(ctx, "", time.Time{}); !errors.Is(err, billing.ErrInvalidInput) {
		return fmt.Errorf("ListInvoices with empty customer: got %v, want ErrInvalidInput", err)
	}
	if _, err := p.GetSubscription(ctx, ""); !errors.Is(err, billing.ErrInvalidInput) {
		return fmt.Errorf("GetSubscription with empty ref: got %v, want ErrInvalidInput", err)
	}
	return nil
}

func addon(p billing.Provider, fx Fixture) error {
	ctx, in := context.Background(), fx.AddonIn
	a, err := p.SetAddonItem(ctx, in)
	if err != nil || a == "" {
		return fmt.Errorf("SetAddonItem enable: ref %q err %v", a, err)
	}
	if b, err := p.SetAddonItem(ctx, in); err != nil || b != a {
		return fmt.Errorf("SetAddonItem must be idempotent for the same key: %q vs %q (%v)", a, b, err)
	}
	in.Enabled = false
	if _, err := p.SetAddonItem(ctx, in); err != nil {
		return fmt.Errorf("SetAddonItem disable: %v", err)
	}
	in.AddonKey = ""
	if _, err := p.SetAddonItem(ctx, in); !errors.Is(err, billing.ErrInvalidInput) {
		return fmt.Errorf("SetAddonItem without addon key: got %v, want ErrInvalidInput", err)
	}
	return nil
}

func webhook(p billing.Provider, _ Fixture) error {
	for _, body := range [][]byte{nil, []byte("{}"), []byte(`{"id":"evt_1","type":"customer.subscription.updated"}`)} {
		ev, err := p.ParseWebhook(context.Background(), http.Header{}, body)
		if err == nil && len(ev) > 0 {
			return fmt.Errorf("unsigned body %q produced %d events", body, len(ev))
		}
	}
	return nil
}
