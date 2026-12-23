package providertest

import (
	"context"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

// fake advertises every capability and implements every operation; the ctx check comes first, as the suite requires.
type fake struct{ ignoreCtx bool }

func (f fake) live(ctx context.Context, fields ...string) error {
	if err := ctx.Err(); err != nil && !f.ignoreCtx {
		return err
	}
	for _, s := range fields {
		if s == "" {
			return billing.ErrInvalidInput
		}
	}
	return nil
}

func (fake) Name() string { return "fake" }
func (fake) Capabilities() billing.Capabilities {
	return billing.Capabilities{ScopedDiscounts: true, InvoiceItems: true, PortalSession: true, MonthlyAndAnnual: true}
}

func (f fake) EnsureCustomer(ctx context.Context, in billing.CustomerInput) (billing.ExternalCustomer, error) {
	return billing.ExternalCustomer{Ref: "fake:" + in.WorkspaceID}, f.live(ctx, in.WorkspaceID)
}

func (f fake) CreateCheckout(ctx context.Context, in billing.CheckoutInput) (billing.RedirectURL, error) {
	return "https://pay.example.test/c", f.live(ctx, in.PlanKey)
}

func (f fake) CreatePortal(ctx context.Context, in billing.PortalInput) (billing.RedirectURL, error) {
	return "https://pay.example.test/p", f.live(ctx, in.CustomerRef)
}

func (f fake) GetSubscription(ctx context.Context, ref string) (billing.SubscriptionSnapshot, error) {
	return billing.SubscriptionSnapshot{Ref: ref}, f.live(ctx, ref)
}

func (f fake) SetSeatQuantity(ctx context.Context, in billing.SeatUpdate) error {
	if err := f.live(ctx, in.SubscriptionRef); err != nil {
		return err
	}
	if in.Quantity < 0 {
		return billing.ErrInvalidInput
	}
	return nil
}

func (f fake) SetCancelAtPeriodEnd(ctx context.Context, ref string, _ bool) error {
	return f.live(ctx, ref)
}

func (f fake) SetAddonItem(ctx context.Context, in billing.AddonItemInput) (string, error) {
	return "fake:" + in.SubscriptionRef + ":" + in.AddonKey, f.live(ctx, in.SubscriptionRef, in.AddonKey)
}

func (f fake) CreateInvoiceItem(ctx context.Context, in billing.InvoiceItemInput) (string, error) {
	return "fake:ii", f.live(ctx, in.CustomerRef)
}

func (f fake) CreateDiscount(ctx context.Context, in billing.DiscountInput) (string, error) {
	return "fake:d", f.live(ctx, in.SubscriptionRef)
}

func (f fake) RemoveDiscount(ctx context.Context, sub, d string) error { return f.live(ctx, sub, d) }

func (f fake) ListInvoices(ctx context.Context, ref string, _ time.Time) ([]billing.InvoiceSnapshot, error) {
	return nil, f.live(ctx, ref)
}

func (f fake) ParseWebhook(ctx context.Context, _ http.Header, _ []byte) ([]billing.ProviderEvent, error) {
	if err := f.live(ctx); err != nil {
		return nil, err
	}
	return nil, billing.ErrInvalidInput
}

// brokenPortal advertises PortalSession but reports it unsupported.
type brokenPortal struct{ fake }

func (brokenPortal) CreatePortal(context.Context, billing.PortalInput) (billing.RedirectURL, error) {
	return "", billing.ErrUnsupported
}
