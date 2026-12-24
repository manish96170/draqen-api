package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// apply classifies and writes one chunk in the transaction: visible ids (the role's own read), their support rows created, locked SKIP LOCKED, and the
// rollup of exactly the locked ids in a later statement. It returns the ids that were locked by others.
func (d *demandRun) apply(ctx context.Context, tx db.Tx, ids []uuid.UUID) (skipped []uuid.UUID, changed int, err error) {
	seen, err := uuidsOf(ctx, tx, sqlDemandSeen, d.ws, ids)
	if err != nil {
		return nil, 0, err
	}
	d.restrict += len(ids) - len(seen)
	if len(seen) == 0 {
		return nil, 0, nil
	}
	if err = d.st.EnsureSupport(ctx, tx, d.ws, seen); err != nil {
		return nil, 0, err
	}
	held, err := uuidsOf(ctx, tx, sqlDemandLock, d.ws, seen)
	if err != nil {
		return nil, 0, err
	}
	for _, id := range seen {
		if !idsHave(held, id) {
			skipped = append(skipped, id)
		}
	}
	if len(held) == 0 {
		return skipped, 0, nil
	}
	rows, err := d.st.Rollup(ctx, tx, d.ws, held)
	if err != nil {
		return nil, 0, err
	}
	return skipped, len(rows), d.noteRates(ctx, tx, held)
}

// noteRates raises the missing-rate notice for a currency WITHOUT a rate (a NULL base also means overflow: the table is checked first).
func (d *demandRun) noteRates(ctx context.Context, tx db.Tx, ids []uuid.UUID) error {
	if d.j.Notifier == nil || d.j.FX == nil {
		return nil
	}
	cur, err := d.st.MissingCurrencies(ctx, tx, d.ws, ids)
	if err != nil || len(cur) == 0 {
		return err
	}
	st, err := d.j.FX.LoadFX(ctx, tx, d.ws, false)
	if err != nil {
		return err
	}
	var missing []string
	for _, c := range cur {
		if _, ok := st.Table.Rates[c]; !ok && c != st.Table.Base {
			missing = append(missing, c)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return d.j.Notifier.MissingRates(ctx, tx, d.ws, missing, FXNoticeKey(d.ws), FXNoticeWindow)
}
