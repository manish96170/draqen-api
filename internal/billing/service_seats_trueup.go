package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

func isUnsupported(err error) bool { return errors.Is(err, ErrUnsupported) }

// TrueupKey is the idempotency key of a period (F25 13.15).
func TrueupKey(ws uuid.UUID, start time.Time) string {
	return "trueup:" + ws.String() + ":" + start.UTC().Format(time.DateOnly)
}

// TrueupHandler is billing.proration_trueup (RULE-20), one workspace per job, for the period in the payload (period_start inclusive,
// period_end exclusive, the billing period that just closed). Retries never double charge: a settled key is a no-op, a pending row is
// resumed with the amount it already holds, and the provider call carries the same key.
func (d SeatJobDeps) TrueupHandler(ctx context.Context, j jobs.Run) error {
	if hosted, err := d.Config.Hosted(ctx); err != nil || !hosted {
		return err
	}
	p, err := jobPayload(j)
	if err != nil {
		return err
	}
	start, err := parseDate(p.PeriodStart)
	if err != nil {
		return err
	}
	end, err := parseDate(p.PeriodEnd)
	if err != nil || !end.After(start) {
		return fmt.Errorf("%w: period", ErrInvalidInput)
	}
	key := TrueupKey(j.Workspace, start)
	row, found, err := d.Store.LedgerByKey(ctx, j.Workspace, key)
	if err != nil || (found && row.Status != StatusPending) {
		return err
	}
	sub, err := d.Subs.Subscription(ctx, j.Workspace)
	if err != nil {
		return err
	}
	if !found {
		if row, err = d.compute(ctx, j.Workspace, sub, start, end, key); err != nil {
			return err
		}
	}
	return d.apply(ctx, row, sub)
}

func (d SeatJobDeps) compute(ctx context.Context, ws uuid.UUID, sub SeatSubscription, start, end time.Time, key string) (LedgerRow, error) {
	q0, err := d.Subs.QuantityAtPeriodStart(ctx, ws, start)
	if err != nil {
		return LedgerRow{}, err
	}
	basis, err := d.Config.TrueupBasis(ctx)
	if err != nil {
		return LedgerRow{}, err
	}
	credit, err := d.Config.CreditRemovedSeats(ctx)
	if err != nil {
		return LedgerRow{}, err
	}
	snaps, err := d.Store.Snapshots(ctx, ws, start, end.AddDate(0, 0, -1))
	if err != nil {
		return LedgerRow{}, err
	}
	days := FillDays(snaps, start, end, q0)
	amt, err := Trueup(TrueupInput{Days: days, Q0: q0, Unit: sub.UnitPriceCents, N: len(days), Basis: basis, Credit: credit})
	if err != nil {
		return LedgerRow{}, err
	}
	status := StatusPending
	if amt == 0 {
		status = StatusSkipped
	}
	res, err := d.Store.AppendAtHead(ctx, ws, key, func(head LedgerHead) (LedgerRow, error) {
		return LedgerRow{ID: d.NewID(), Workspace: ws, Kind: KindTrueupComputed, OccurredAt: d.Clock.Now(), After: head.After, Status: status, Key: key,
			UnitCents: sub.UnitPriceCents, Currency: sub.Currency, AmountCents: &amt, PeriodStart: start, PeriodEnd: end}, nil
	})
	if err != nil {
		return LedgerRow{}, err
	}
	return res.Row, nil
}

func (d SeatJobDeps) apply(ctx context.Context, row LedgerRow, sub SeatSubscription) error {
	if row.Status != StatusPending || row.AmountCents == nil {
		return nil
	}
	ref, err := d.Provider.CreateInvoiceItem(ctx, InvoiceItemInput{CustomerRef: sub.CustomerRef, Currency: row.Currency, AmountCents: *row.AmountCents,
		Description: "Seat true-up " + row.PeriodStart.Format(time.DateOnly) + " to " + row.PeriodEnd.Format(time.DateOnly), IdempotencyKey: row.Key,
		PeriodStart: row.PeriodStart, PeriodEnd: row.PeriodEnd})
	if err != nil {
		return err
	}
	if err := d.Store.SettleTrueup(ctx, row.Workspace, row.Key, StatusApplied, ref); err != nil {
		return err
	}
	return d.Events.Emit(ctx, SeatEventOut{Workspace: row.Workspace, Type: "billing.trueup_applied", Key: row.Key, Payload: map[string]any{
		"period_start": row.PeriodStart.Format(time.DateOnly), "period_end": row.PeriodEnd.Format(time.DateOnly), "amount_cents": *row.AmountCents, "external_ref": ref}})
}
