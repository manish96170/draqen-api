package billing

import (
	"context"
	"net/http"
	"time"
)

// Provider is the provider-agnostic billing adapter (F25 2.3). Every method honours ctx, never logs card data and returns errors that
// wrap ErrUnsupported, ErrInvalidInput, ErrNotFound or ErrProviderFailed so callers can map them to a code.
type Provider interface {
	Name() string
	Capabilities() Capabilities
	EnsureCustomer(ctx context.Context, in CustomerInput) (ExternalCustomer, error)
	CreateCheckout(ctx context.Context, in CheckoutInput) (RedirectURL, error)
	CreatePortal(ctx context.Context, in PortalInput) (RedirectURL, error)
	GetSubscription(ctx context.Context, ref string) (SubscriptionSnapshot, error)
	SetSeatQuantity(ctx context.Context, in SeatUpdate) error
	SetCancelAtPeriodEnd(ctx context.Context, ref string, cancel bool) error
	SetAddonItem(ctx context.Context, in AddonItemInput) (itemRef string, err error)
	CreateInvoiceItem(ctx context.Context, in InvoiceItemInput) (externalRef string, err error)
	CreateDiscount(ctx context.Context, in DiscountInput) (discountRef string, err error)
	RemoveDiscount(ctx context.Context, subscriptionRef, discountRef string) error
	ListInvoices(ctx context.Context, customerRef string, since time.Time) ([]InvoiceSnapshot, error)
	ParseWebhook(ctx context.Context, h http.Header, body []byte) ([]ProviderEvent, error)
}
