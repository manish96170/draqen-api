// Package manual is the billing adapter that makes no external call: the instance admin edits plans by hand (invoiced Enterprise
// customers, licensed deployments and tests). Calls that need a real provider return billing.ErrUnsupported.
package manual

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/manish96170/draqen-api/internal/billing"
)

// Name is the registry name and the value of instance_config billing.provider.
const Name = "manual"

// Provider implements billing.Provider without state or network.
type Provider struct{}

var _ billing.Provider = Provider{}

// New returns the manual adapter.
func New() Provider { return Provider{} }

func (Provider) Name() string { return Name }

// Capabilities reports no scoped discounts, invoice items or portal: the manual adapter offers none of them.
func (Provider) Capabilities() billing.Capabilities {
	return billing.Capabilities{MonthlyAndAnnual: true}
}

func need(ctx context.Context, fields ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, f := range fields {
		if f == "" {
			return fmt.Errorf("%w: missing field", billing.ErrInvalidInput)
		}
	}
	return nil
}

func (Provider) EnsureCustomer(ctx context.Context, in billing.CustomerInput) (billing.ExternalCustomer, error) {
	if err := need(ctx, in.WorkspaceID); err != nil {
		return billing.ExternalCustomer{}, err
	}
	return billing.ExternalCustomer{Ref: "manual:" + in.WorkspaceID}, nil
}

func (Provider) CreateCheckout(ctx context.Context, _ billing.CheckoutInput) (billing.RedirectURL, error) {
	return "", unsupported(ctx)
}

func (Provider) CreatePortal(ctx context.Context, _ billing.PortalInput) (billing.RedirectURL, error) {
	return "", unsupported(ctx)
}

// GetSubscription finds nothing: the manual adapter keeps no subscription, the plan is edited in place.
func (Provider) GetSubscription(ctx context.Context, ref string) (billing.SubscriptionSnapshot, error) {
	if err := need(ctx, ref); err != nil {
		return billing.SubscriptionSnapshot{}, err
	}
	return billing.SubscriptionSnapshot{}, fmt.Errorf("%w: manual adapter holds no subscriptions", billing.ErrNotFound)
}

// SetSeatQuantity only validates; the seat count is a number the admin reads on the console.
func (Provider) SetSeatQuantity(ctx context.Context, in billing.SeatUpdate) error {
	if err := need(ctx, in.SubscriptionRef); err != nil {
		return err
	}
	if in.Quantity < 0 {
		return fmt.Errorf("%w: negative quantity", billing.ErrInvalidInput)
	}
	return nil
}

func (Provider) SetCancelAtPeriodEnd(ctx context.Context, ref string, _ bool) error {
	return need(ctx, ref)
}

// SetAddonItem records only: the reference is derived from the inputs, so a repeat call returns the same value.
func (Provider) SetAddonItem(ctx context.Context, in billing.AddonItemInput) (string, error) {
	if err := need(ctx, in.SubscriptionRef, in.AddonKey); err != nil {
		return "", err
	}
	return "manual:addon:" + in.SubscriptionRef + ":" + in.AddonKey, nil
}

func (Provider) CreateInvoiceItem(ctx context.Context, _ billing.InvoiceItemInput) (string, error) {
	return "", unsupported(ctx)
}

func (Provider) CreateDiscount(ctx context.Context, _ billing.DiscountInput) (string, error) {
	return "", unsupported(ctx)
}

func (Provider) RemoveDiscount(ctx context.Context, _, _ string) error { return unsupported(ctx) }

// ListInvoices returns no invoices: the manual adapter invoices off platform.
func (Provider) ListInvoices(ctx context.Context, customerRef string, _ time.Time) ([]billing.InvoiceSnapshot, error) {
	if err := need(ctx, customerRef); err != nil {
		return nil, err
	}
	return []billing.InvoiceSnapshot{}, nil
}

// ParseWebhook never accepts a body: there is no signature to verify, so nothing is trusted.
func (Provider) ParseWebhook(ctx context.Context, _ http.Header, _ []byte) ([]billing.ProviderEvent, error) {
	return nil, unsupported(ctx)
}

func unsupported(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return billing.ErrUnsupported
}
