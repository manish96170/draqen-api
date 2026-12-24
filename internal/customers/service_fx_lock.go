package customers

import (
	"context"
	"strconv"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// lockFXShared is step 0 of the lock order: a writer that converts ARR holds the shared FX lock until commit. A module without the FX port converts nothing
// and takes no lock.
func (s *Service) lockFXShared(ctx context.Context, tx db.Tx, ws uuid.UUID, converts bool) error {
	if !converts || s.opt.FX == nil {
		return nil
	}
	return s.store.LockFXShared(ctx, tx, ws)
}

// EditRebaseKey is the logical trigger id of an ARR write: the customer and the version its write commits.
func EditRebaseKey(ws, customer uuid.UUID, version int) string {
	return RebaseKind + ":" + ws.String() + ":c:" + customer.String() + ":" + strconv.Itoa(version)
}

// queueEditRebase is the trigger "arr_cents/currency edit" of customer.arr_rebase (addenda F14-events.md): in the transaction of the write (create, edit or
// clear) it queues an EDIT-mode job, which scans nothing and only dispatches the targeted follow-ups of that customer. The key names the customer and the
// version the write commits, so two writes never share a job and a running one never swallows a later one.
func (s *Service) queueEditRebase(ctx context.Context, tx db.Tx, c Customer, sv int) error {
	fv := ""
	if c.ARRBaseFX != nil {
		fv = *c.ARRBaseFX
	}
	p := RebasePayload{Mode: ModeEdit, CustomerID: c.ID, CustomerVersion: c.Version + 1, FXVersion: fv, SettingsVersion: sv}
	_, err := s.enqueue()(ctx, tx, RebaseKind, p, jobs.JobOpts{DedupeKey: EditRebaseKey(c.WorkspaceID, c.ID, c.Version+1)})
	return err
}

// noteMissingRate raises the missing-rate notice (RULE-56) when a write left a customer with an ARR and no base. It enqueues no rebase: the rows are
// already at the current version. The notice is deduplicated per workspace per 24 h by the notifier port, in the transaction of the write.
func (s *Service) noteMissingRate(ctx context.Context, tx db.Tx, c Customer) error {
	if s.opt.Notifier == nil || c.ARRCents == nil || c.Currency == nil || c.ARRBaseCents != nil || s.opt.FX == nil {
		return nil
	}
	return s.opt.Notifier.MissingRates(ctx, tx, c.WorkspaceID, []string{*c.Currency}, FXNoticeKey(c.WorkspaceID), FXNoticeWindow)
}
