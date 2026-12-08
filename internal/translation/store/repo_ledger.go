package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/translation"
)

// dedupeWindow is how many applied commits a ledger remembers.
const dedupeWindow = 8192

// PgLedger implements translation.Ledger over translation_usage with the app role. Reserve serialises the reservations of one workspace
// and month with a transaction-scoped advisory lock and then does the cap check and the counter update in ONE statement, so concurrent
// reservations can never add up to more than a cap.
type PgLedger struct {
	db   db.DB
	seen *dedupe
}

var _ translation.Ledger = (*PgLedger)(nil)

func NewPgLedger(d db.DB) (*PgLedger, error) {
	if d == nil {
		return nil, errors.New("translation store: PgLedger needs a DB")
	}
	return &PgLedger{db: d, seen: newDedupe(dedupeWindow)}, nil
}

func (l *PgLedger) Reserve(ctx context.Context, r translation.ReserveRequest) (translation.Reservation, error) {
	res := translation.Reservation{WS: r.WS, Month: translation.MonthStart(r.Month), Provider: r.Provider, Chars: r.Chars}
	if r.Chars <= 0 || r.Provider == "" {
		return res, errors.New("translation store: reserve needs a provider and a positive amount")
	}
	excl := r.PlanExclude
	if excl == nil {
		excl = []string{}
	}
	err := l.db.WithTx(ctx, db.TxOptions{Workspace: r.WS}, func(ctx context.Context, tx db.Tx) error {
		if _, err := tx.Exec(ctx, sqlBudgetLock, "translation-budget:"+r.WS.String()+":"+res.Month.Format("2006-01")); err != nil {
			return err
		}
		var used int64
		err := tx.QueryRow(ctx, sqlBudgetReserve, r.WS, res.Month, r.Provider, r.Chars, r.PlanCap, r.ProviderCap, excl).Scan(&used)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		return l.refusal(ctx, tx, r, res.Month, excl)
	})
	return res, err
}

// refusal names the cap that refused (plan first), reading under the same lock.
func (l *PgLedger) refusal(ctx context.Context, tx db.Tx, r translation.ReserveRequest, month time.Time, excl []string) error {
	var plan, prov int64
	if err := tx.QueryRow(ctx, sqlBudgetUsed, r.WS, month, excl, r.Provider).Scan(&plan, &prov); err != nil {
		return err
	}
	if r.PlanCap != nil && plan+r.Chars > *r.PlanCap {
		return translation.ErrPlanCap
	}
	return translation.ErrProviderCap
}

func (l *PgLedger) Commit(ctx context.Context, res translation.Reservation, o translation.Outcome) (bool, error) {
	if o.RequestID == "" || res.Provider == "" {
		return false, errors.New("translation store: commit needs a request id and a provider")
	}
	key := o.DedupeKey(res)
	if !l.seen.claim(res.WS, key) {
		return false, nil
	}
	delta := o.Billed - res.Chars
	if o.HitsOnly {
		delta = 0
	}
	err := l.db.WithTx(ctx, db.TxOptions{Workspace: res.WS}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, sqlUsageCommit, res.WS, translation.MonthStart(res.Month), res.Provider, delta, o.Requests, o.CacheHits,
			o.CacheHitChars, o.Failures, o.CostMicros)
		return err
	})
	if err != nil {
		l.seen.forget(res.WS, key)
		return false, err
	}
	return true, nil
}
