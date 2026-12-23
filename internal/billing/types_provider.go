package billing

import (
	"encoding/json"
	"time"
)

// Normalised provider event kinds (F25 2.3).
const (
	EventSubscriptionUpdated = "subscription.updated"
	EventSubscriptionDeleted = "subscription.deleted"
	EventInvoiceUpdated      = "invoice.updated"
	EventInvoicePaymentFail  = "invoice.payment_failed"
	EventCheckoutCompleted   = "checkout.completed"
)

// Capabilities tells callers which optional behaviour a provider has; a false flag means the matching call returns ErrUnsupported.
type Capabilities struct {
	ScopedDiscounts  bool
	InvoiceItems     bool
	PortalSession    bool
	MonthlyAndAnnual bool
}

// RedirectURL is a provider hosted page (checkout or portal).
type RedirectURL string

// CustomerInput creates or finds the provider customer of a workspace.
type CustomerInput struct {
	WorkspaceID, Name, Email string
}

// ExternalCustomer is the provider side customer reference.
type ExternalCustomer struct{ Ref string }

// CheckoutInput starts a checkout for a plan, interval and seat count.
type CheckoutInput struct {
	WorkspaceID, CustomerRef, PlanKey, Interval string
	Seats                                       int
	SuccessURL, CancelURL, VoucherRef           string
	IdempotencyKey                              string
}

// PortalInput opens the provider portal (payment method, tax ids, invoices).
type PortalInput struct{ CustomerRef, ReturnURL string }

// SubscriptionSnapshot is the provider's current view of a subscription; UpdatedAt orders snapshots (RULE-23).
type SubscriptionSnapshot struct {
	Ref, CustomerRef, Status, PlanKey, Interval string
	Seats                                       int
	CancelAtPeriodEnd                           bool
	PeriodStart, PeriodEnd, UpdatedAt           time.Time
}

// SeatUpdate sets the billed quantity without proration.
type SeatUpdate struct {
	SubscriptionRef, IdempotencyKey string
	Quantity                        int
}

// AddonItemInput adds (Enabled) or removes at period end a flat add-on line item (F25 7.12).
type AddonItemInput struct {
	SubscriptionRef, AddonKey, IdempotencyKey string
	Enabled                                   bool
}

// InvoiceItemInput is a discountable pending invoice item, for example a seat true-up.
type InvoiceItemInput struct {
	CustomerRef, Currency, Description, IdempotencyKey string
	AmountCents                                        int64
	PeriodStart, PeriodEnd                             time.Time
}

// DiscountInput maps a voucher to a provider discount. Kind is percent, amount or free_months.
type DiscountInput struct {
	SubscriptionRef, Kind, Scope, Currency, IdempotencyKey string
	PercentOff, Months                                     int
	AmountCents                                            int64
}

// InvoiceSnapshot is a read-only provider invoice.
type InvoiceSnapshot struct {
	Ref, CustomerRef, Status, Currency, HostedURL, PDFURL string
	AmountDueCents, AmountPaidCents                       int64
	PeriodStart, PeriodEnd, CreatedAt                     time.Time
}

// ProviderEvent is a normalised webhook event; ID is the provider event id used for idempotency.
type ProviderEvent struct {
	ID, Kind, Provider           string
	OccurredAt                   time.Time
	SubscriptionRef, CustomerRef string
	Payload                      json.RawMessage
}
