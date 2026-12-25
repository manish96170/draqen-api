package billing

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ErrNoSeatTx: the Postgres seat store works only inside the caller's transaction (db.WithTx puts it into ctx), which must run as draqen_worker:
// the ledger functions of schema billing are executable by that role alone (F25-U05-pg, B96 option A).
var ErrNoSeatTx = errors.New("billing: no transaction in context for the seat store")

// PgSeatStore is SeatStore over the SECURITY DEFINER functions of migration 20261225010000. It holds no state; the transaction rides in ctx.
type PgSeatStore struct{}

var _ SeatStore = PgSeatStore{}

func seatQ(ctx context.Context) (db.Querier, error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Q == nil {
		return nil, ErrNoSeatTx
	}
	return ti.Q, nil
}

// AppendAtHead: seat_ledger_begin takes the workspace ledger lock (held to commit) and answers the key and the head; build runs under the lock; seat_ledger_append
// re-checks the head and the arithmetic inside the database and inserts.
func (s PgSeatStore) AppendAtHead(ctx context.Context, ws uuid.UUID, key string, build func(head LedgerHead) (LedgerRow, error)) (AppendResult, error) {
	q, err := seatQ(ctx)
	if err != nil {
		return AppendResult{}, err
	}
	var existing bool
	var headID *uuid.UUID
	var after int64
	if err := q.QueryRow(ctx, sqlSeatLedgerBegin, ws, key).Scan(&existing, &headID, &after); err != nil {
		return AppendResult{}, err
	}
	if existing {
		row, _, err := s.LedgerByKey(ctx, ws, key)
		return AppendResult{Row: row, Existing: true}, err
	}
	head := LedgerHead{After: Seats(after)}
	if headID != nil {
		head.ID = *headID
	}
	row, err := build(head)
	if err != nil {
		return AppendResult{}, err
	}
	if err := insertLedgerRow(ctx, q, ws, head, row); err != nil {
		return AppendResult{}, err
	}
	return AppendResult{Row: row, Before: head}, nil
}

func insertLedgerRow(ctx context.Context, q db.Querier, ws uuid.UUID, head LedgerHead, r LedgerRow) error {
	_, err := q.Exec(ctx, sqlSeatLedgerAppend,
		ws, nilUUID(head.ID), r.ID, r.Key, r.Kind, r.OccurredAt, nilUUID(r.UserID), nilStr(r.MemberType), int64(r.Delta), int64(r.After), r.PlanKey,
		nilInt(r.UnitCents), nilStr(r.Currency), r.AmountCents, nilDay(r.PeriodStart), nilDay(r.PeriodEnd), r.Status, nilUUID(r.SourceEventID))
	return err
}

func (PgSeatStore) LedgerByKey(ctx context.Context, ws uuid.UUID, key string) (LedgerRow, bool, error) {
	q, err := seatQ(ctx)
	if err != nil {
		return LedgerRow{}, false, err
	}
	var r LedgerRow
	var user, src *uuid.UUID
	var member, cur, ext *string
	var unit *int32
	var ps, pe *time.Time
	var delta, after int64
	err = q.QueryRow(ctx, sqlSeatLedgerByKey, ws, key).Scan(&r.ID, &user, &src, &r.Kind, &member, &r.PlanKey,
		&r.Status, &r.Key, &cur, &ext, &r.OccurredAt, &delta, &after, &unit, &r.AmountCents, &ps, &pe)
	if errors.Is(err, pgx.ErrNoRows) {
		return LedgerRow{}, false, nil
	}
	if err != nil {
		return LedgerRow{}, false, err
	}
	r.Workspace, r.Delta, r.After, r.OccurredAt = ws, Seats(delta), Seats(after), r.OccurredAt.UTC()
	r.UserID, r.SourceEventID = derefUUID(user), derefUUID(src)
	r.MemberType, r.Currency, r.ExternalRef = derefStr(member), derefStr(cur), derefStr(ext)
	if unit != nil {
		r.UnitCents = int64(*unit)
	}
	if ps != nil {
		r.PeriodStart = ps.UTC()
	}
	if pe != nil {
		r.PeriodEnd = pe.UTC()
	}
	return r, true, nil
}

func (PgSeatStore) Head(ctx context.Context, ws uuid.UUID) (LedgerHead, error) {
	q, err := seatQ(ctx)
	if err != nil {
		return LedgerHead{}, err
	}
	var id uuid.UUID
	var after int64
	err = q.QueryRow(ctx, sqlSeatLedgerHead, ws).Scan(&id, &after)
	if errors.Is(err, pgx.ErrNoRows) {
		return LedgerHead{}, nil
	}
	return LedgerHead{ID: id, After: Seats(after)}, err
}

func (PgSeatStore) SettleTrueup(ctx context.Context, ws uuid.UUID, key, status, ref string) error {
	q, err := seatQ(ctx)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, sqlSeatTrueupSettle, ws, key, status, nilStr(ref))
	return err
}
