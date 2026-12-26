package customers

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// pageOut is what one page transaction decided; the job adds it to its totals only after the transaction COMMITTED.
type pageOut struct {
	skipped             []uuid.UUID // locked by others: retried
	changed, restricted int         // rows written; issues hidden from the role
	lost                []uuid.UUID // issues with links and no committed issue_support row yet (pending: healed after the pages)
}

// apply classifies and writes one chunk in the transaction. The job NEVER creates issue_support rows (an INSERT would wait on another transaction's
// uncommitted insert BEFORE the SKIP LOCKED statement and so break the nonblocking contract): an issue with no committed row is reported as pending (the
// link write that creates demand creates the row itself). Existing rows are locked FOR UPDATE SKIP LOCKED in ONE statement and exactly those are rolled up in a
// LATER statement; the others are skipped for the retry pass. The page that changes rows stages customer_demand.recomputed in the same transaction (see the end).
func (d *demandRun) apply(ctx context.Context, tx db.Tx, ids []uuid.UUID) (out pageOut, err error) {
	seen, err := uuidsOf(ctx, tx, sqlDemandSeen, d.ws, ids)
	if err != nil {
		return out, err
	}
	out.restricted = len(ids) - len(seen)
	have, err := uuidsOf(ctx, tx, sqlDemandExist, d.ws, seen)
	if err != nil {
		return out, err
	}
	for _, id := range seen {
		if !idsHave(have, id) {
			out.lost = append(out.lost, id)
		}
	}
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
	if err = d.afterApply(); err != nil || len(rows) == 0 {
		return out, err
	}
	// the page's event, in the page's own transaction, AFTER its last domain statement (audit.write follows every domain statement): a crash after the commit keeps
	// it, and a retry that finds nothing left to repair stages none. The catalogue describes one event per run; per-page events with distinct keys are the only
	// crash-safe shape without a durable run counter (jobs.Run has none). Flagged for the owner.
	// Key: demand:{job}:{attempt}:{first CHANGED issue id}. A retry of a partial page ([A,B] with B locked, then [A,B] again with only B changed) names a different first
	// changed issue, and a later attempt another attempt number, so two events of one job never share a key and a repair is never rolled back by a duplicate.
	changed := sortIDs(rows)
	considered, err := d.st.DistinctCustomers(ctx, tx, d.ws, changed)
	if err != nil {
		return out, err
	}
	return out, events.From(tx).Emit(ctx, EventDemandRecomputed(d.run.ID, len(rows), considered, d.p.Trigger, d.p.FXVersion, itoaInt(d.run.Attempt)+":"+changed[0].String()))
}

func (d *demandRun) afterApply() error {
	if d.j.AfterApply != nil {
		return d.j.AfterApply()
	}
	return nil
}

// page runs one page in its own transaction: ids come from the fixed chunk or, when read is set, from a keyset read in the same transaction (an empty read ends
// the scan). It returns the COMMITTED result and adds it to the totals only then.
func (d *demandRun) page(ctx context.Context, chunk []uuid.UUID, read func(context.Context, db.Tx) ([]uuid.UUID, error)) (ids []uuid.UUID, out pageOut, err error) {
	{
		out = pageOut{}
		err = d.j.DB.WithTx(ctx, db.TxOptions{Workspace: d.ws}, func(ctx context.Context, tx db.Tx) (err error) {
			if ids = chunk; read != nil {
				if ids, err = read(ctx, tx); err != nil || len(ids) == 0 {
					return err
				}
			}
			out, err = d.apply(ctx, tx, ids)
			return err
		})
	}
	if err == nil {
		d.written += out.changed
		d.restrict += out.restricted
		d.lostIDs = append(d.lostIDs, out.lost...)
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

func itoaInt(n int) string { return strconv.Itoa(n) }
