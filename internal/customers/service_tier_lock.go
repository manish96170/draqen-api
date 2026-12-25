package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// LOCK ORDER of every writer of this module (one total order, so no cycle can form). A writer takes the steps it needs, never a lower step after a higher one,
// and every set of rows of one step in ASCENDING id order. The database's implicit foreign-key locks count: an INSERT or UPDATE that references a row takes it
// FOR KEY SHARE at that moment, so the referenced row must be locked at its own step first.
//
//	0.  the FX advisory lock (FXLockKey): EXCLUSIVE for a rate-table save, SHARED for ARR writes and every rebase batch
//	0b. the health config advisory lock (customers.health:<ws>): EXCLUSIVE for a config save, SHARED for every health batch
//	1.  the tier advisory lock (LockTiers)
//	2.  the tier rows: FOR SHARE by a customer writer, FOR UPDATE by a tier writer (an archive: source and target together, ascending)
//	3.  the creators' advisory lock (LockCreate): limit, name and slug checks
//	4.  the customer rows: FOR UPDATE to write; FOR SHARE for a lifecycle guard (RequireAcceptsNew: no request on an archived customer); FOR KEY SHARE for a
//	    referenced customer (a link names it). A request LINK on an archived customer is allowed (RULE-4 refuses only NEW requests); a deleted or merged one is a 404
//	4b. the hide-label row of a visibility save, FOR KEY SHARE (after the customer row: the customer's foreign key to the label takes it at the write)
//	    The visibility recompute job (VisibilityJob) takes only this step: the customer row FOR SHARE per page, then reads issues (no lock) and stages events.
//	    The display-settings write (PutDisplaySettings) takes no customer row: the hide label FOR KEY SHARE (4b), then the settings rows inside the port, then audit.
//	5.  the contact rows, FOR KEY SHARE, of a request that names a contact (the contact deleter holds the contact, then nulls the requests that name it)
//	6.  the issue rows, ascending, FOR SHARE through the IssueAccess port or LockIssues. EVERY required issue must really be locked: a row the role cannot see (row
//	    security, a security level) is never locked, so the writer fails closed with ErrIssueNotLockable BEFORE any mutation (lane A, QD-14/B96: the privileged read)
//	7.  the request rows, ascending, FOR UPDATE; a delete or restore pre-reads its issue ids, locks 6 and 7, re-reads the links and retries on a grown set
//	8.  the missing issue_support rows are created in ASCENDING issue id order, then the support rows are locked FOR UPDATE ascending
//	9.  the link mutation, then the rollup in a LATER statement (fresh snapshot), then events and audit last (audit.write follows every domain statement)
//
// The reconcile job takes only support rows, FOR UPDATE SKIP LOCKED, and never creates one inside a page: an issue with links and no row is healed afterwards, one small
// transaction per issue: the ISSUE row FOR SHARE first (step 6, a writer that holds the issue and then creates the support row must not wait on an uncommitted healer
// insert), then the insert, which also references the workspace and the team (rows nothing locks exclusively here). An issue the role cannot lock stays pending, a lock
// timeout leaves it pending too, and the run ends with ErrDemandRetryLater, never a silent success.
// PHYSICAL deletes and purges (customer, contact, issue) and the foreign-key cascades they fire (ON DELETE CASCADE / SET NULL on links, requests, support rows)
// take row locks in the order of the cascade, not of this list: the units that own them (lane A purge jobs, lane B issue delete) MUST prelock the affected
// children in the order above and revalidate their sets before deleting. This module only soft-deletes.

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
