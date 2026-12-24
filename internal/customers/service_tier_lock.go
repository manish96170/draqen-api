package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// LOCK ORDER of every writer of this module that touches a tier, a tier choice or the creators' lock (one order, so no cycle can form):
//
//	0. the FX advisory lock (FXLockKey): EXCLUSIVE for a rate-table save (PutFXRates), SHARED for a customer create or patch that sets arr_cents or currency
//	   and for every batch of the rebase job, until commit (a save never interleaves with a conversion, and a row converted under table A is always seen by
//	   the rebase of table B)
//	0b. the health config lock (customers.health:<ws>, F14-U-11): EXCLUSIVE for a health config save (PutHealthConfig), SHARED for every batch of the health job until commit (a
//	   save never interleaves with a batch, and a batch rechecks enabled and the config version under it); taken before any customer row of the job, never together with steps 1 to 3
//	0c. the demand locks (F14-U-09, a writer of requests, links or the rollup; after step 0 and 0b when it needs them, before any of steps 1 to 4, which it never takes):
//	   the affected ISSUE rows FOR SHARE ascending (through the IssueAccess port, or LockIssues for ids already authorized) -> the request rows FOR UPDATE ascending ->
//	   the missing issue_support rows created -> the issue_support rows FOR UPDATE ascending -> the link mutation -> the rollup in a LATER statement (fresh snapshot) -> events.
//	   A request writer that ASSIGNS A CONTACT locks that contact row FOR KEY SHARE first, before the request row (contact -> request): the hard delete of a contact holds the
//	   contact and then updates the requests that name it (ON DELETE SET NULL), so the opposite order would be a cycle. A contact deleted while the writer waits ends the
//	   wait with no row: a typed 422, never a raw foreign-key error. LANE A (QD-14/B96): an issue hidden from the role by row security cannot be locked FOR SHARE; its
//	   issue_support row (no security level) is locked instead, and a hidden issue WITHOUT one stops the writer with ErrIssueNotLockable before any mutation.
//	   Delete and restore pre-read the issue ids, lock in this order and re-read the links under the request lock; a grown set is ErrLinksChanged (fresh transaction).
//	   The reconcile job takes only issue_support rows, FOR UPDATE SKIP LOCKED (never waits), so it closes no cycle.
//	1. the tier advisory lock (LockTiers): tier writers (create, update, archive and its move) and every customer writer that names or defaults a tier
//	2. the tier rows, FOR SHARE by a customer writer, FOR UPDATE by a tier writer; several rows in ascending id order
//	3. the creators' advisory lock (LockCreate): limit, name and slug checks of create, patch (name or slug) and restore
//	4. the customer row (FOR UPDATE), the moved customers last, in ascending id order
//	5. the events (audit.write is the last step before the sync id)
//
// A writer that needs none of a step skips it; it never takes a lower step after a higher one. A customer patch that names no tier, and archive, delete
// and restore of a customer, start at step 3 or 4 and so cannot meet the tier writers in a cycle.

// lockTier is step 1 and 2 of a customer write that names a new tier: the tier lock, then the tier row FOR SHARE (checkTier decides on it later).
func (s *Service) lockTier(ctx context.Context, tx db.Tx, ws uuid.UUID, tier Field[*uuid.UUID]) error {
	if !tier.Set || tier.Val == nil {
		return nil
	}
	if err := s.store.LockTiers(ctx, tx, ws); err != nil {
		return err
	}
	_, err := s.store.TierUsable(ctx, tx, ws, *tier.Val)
	return err
}
