package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// pageOut is what one page transaction decided; the job adds it to its totals only after the transaction COMMITTED.
type pageOut struct {
	skipped                   []uuid.UUID // locked by others: retried
	changed, restricted, lost int         // rows written; issues hidden from the role; issues with no issue_support row yet (pending)
	evented                   bool        // this page staged customer_demand.recomputed
}

// apply classifies and writes one chunk in the transaction. The job NEVER creates issue_support rows (an INSERT would wait on another transaction's
// uncommitted insert BEFORE the SKIP LOCKED statement and so break the nonblocking contract): an issue with no committed row is reported as pending (the
// link write that creates demand creates the row itself). Existing rows are locked FOR UPDATE SKIP LOCKED in ONE statement and exactly those are rolled up in a
// LATER statement; the others are skipped for the retry pass. The page that first changes rows stages customer_demand.recomputed IN its own transaction (event
// last: audit.write follows every domain statement), so a crash after the commit loses nothing.
func (d *demandRun) apply(ctx context.Context, tx db.Tx, ids []uuid.UUID, withEvent bool) (out pageOut, err error) {
	seen, err := uuidsOf(ctx, tx, sqlDemandSeen, d.ws, ids)
	if err != nil {
		return out, err
	}
	out.restricted = len(ids) - len(seen)
	have, err := uuidsOf(ctx, tx, sqlDemandExist, d.ws, seen)
	if err != nil {
		return out, err
	}
	out.lost = len(seen) - len(have)
	held, err := uuidsOf(ctx, tx, sqlDemandLock, d.ws, have)
	if err != nil {
		return out, err
	}
	for _, id := range have {
		if !idsHave(held, id) {
			out.skipped = append(out.skipped, id)
		}
	}
	if len(held) == 0 {
		return out, d.afterApply()
	}
	rows, err := d.st.Rollup(ctx, tx, d.ws, held)
	if err != nil {
		return out, err
	}
	out.changed = len(rows)
	if err = d.noteRates(ctx, tx, held); err != nil {
		return out, err
	}
	if d.j.Demand != nil && len(rows) > 0 {
		if err = d.j.Demand.PublishDemand(ctx, tx, d.ws, rows); err != nil {
			return out, err
		}
	}
	if err = d.afterApply(); err != nil || !withEvent || len(rows) == 0 {
		return out, err
	}
	out.evented = true
	return out, events.From(tx).Emit(ctx, EventDemandRecomputed(d.run.ID, len(rows), d.considered(), d.p.Trigger, d.p.FXVersion))
}

func (d *demandRun) afterApply() error {
	if d.j.AfterApply != nil {
		return d.j.AfterApply()
	}
	return nil
}

// page runs one page in its own transaction: ids come from the fixed chunk or, when read is set, from a keyset read in the same transaction (an empty read ends
// the scan). It returns the COMMITTED result and adds it to the totals only then. customer_demand.recomputed is staged by the first page of THIS attempt that
// changes rows (key demand:{job_id}): the outbox unique key includes created_at, so a later attempt cannot be deduplicated by the database; a retry that finds
// nothing left to change stages none, a retry that repairs more rows stages one more (at-least-once, recorded as an ambiguity).
func (d *demandRun) page(ctx context.Context, chunk []uuid.UUID, read func(context.Context, db.Tx) ([]uuid.UUID, error)) (ids []uuid.UUID, out pageOut, err error) {
	with := !d.evented
	{
		out = pageOut{}
		err = d.j.DB.WithTx(ctx, db.TxOptions{Workspace: d.ws}, func(ctx context.Context, tx db.Tx) (err error) {
			if ids = chunk; read != nil {
				if ids, err = read(ctx, tx); err != nil || len(ids) == 0 {
					return err
				}
			}
			out, err = d.apply(ctx, tx, ids, with)
			return err
		})
	}
	if err == nil {
		d.written += out.changed
		d.restrict += out.restricted
		d.pending += out.lost
		d.evented = d.evented || out.evented
	}
	return ids, out, err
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
