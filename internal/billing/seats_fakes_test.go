package billing_test

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/billing"
)

func (f *fakes) Subscription(context.Context, uuid.UUID) (billing.SeatSubscription, error) {
	return f.sub, nil
}
func (f *fakes) QuantityAtPeriodStart(context.Context, uuid.UUID, time.Time) (int, error) {
	return f.q0, nil
}
func (f *fakes) TrueupBasis(context.Context) (string, error)      { return f.basis, nil }
func (f *fakes) CreditRemovedSeats(context.Context) (bool, error) { return f.credit, nil }
func (f *fakes) Hosted(context.Context) (bool, error)             { return f.hosted, nil }
func (f *fakes) Emit(_ context.Context, e billing.SeatEventOut) error {
	f.emitted = append(f.emitted, e)
	return nil
}
func (f *fakes) Enqueue(_ context.Context, kind string, _ uuid.UUID, _ any, dedupe string, _ time.Duration) error {
	f.enqueued = append(f.enqueued, kind+"|"+dedupe)
	return nil
}
func (f *fakes) SetGauge(_ context.Context, _ uuid.UUID, m string, v int64) error {
	f.gauges[m] = v
	return nil
}
func (f *fakes) Claim(_ context.Context, job string, _ uuid.UUID, day time.Time) (bool, error) {
	k := job + day.Format(time.DateOnly)
	first := !f.runs[k]
	f.runs[k] = true
	return first, nil
}
func (f *fakes) SetSeatQuantity(_ context.Context, in billing.SeatUpdate) error {
	f.qtySets = append(f.qtySets, in)
	return nil
}
func (f *fakes) CreateInvoiceItem(_ context.Context, in billing.InvoiceItemInput) (string, error) {
	if f.failItem > 0 {
		f.failItem--
		return "", billing.ErrProviderFailed
	}
	f.invItems = append(f.invItems, in)
	return "ii_" + in.IdempotencyKey, nil
}
