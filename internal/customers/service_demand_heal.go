package customers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// heal creates the issue_support rows of the pending issues (links, no row), one tiny transaction per issue in ascending id order AFTER the pages, then rolls the
// healed issues up like a retry chunk. An INSERT that meets another transaction's uncommitted insert waits only until the platform lock timeout (55P03): that issue
// stays pending, the run ends with ErrDemandRetryLater (never a silent success) and the rerun repairs it once the other transaction ended. The insert takes the
// issue row's KEY SHARE (the FK) only AFTER the row is inserted, so the healer takes the ISSUE row FOR SHARE FIRST (the lock order: issue before support): a writer that
// holds the issue and then creates the support row cannot wait on an uncommitted healer insert while the healer waits for the issue. The insert also references
// the workspace and the team (their key-share locks are taken on rows nothing else locks exclusively). An issue the role cannot lock (row security: QD-14, lane A)
// is skipped as pending.
func (d *demandRun) heal(ctx context.Context, size int, locked *[]uuid.UUID) error {
	var healed []uuid.UUID
	for _, id := range sortIDs(d.lostIDs) {
		if err := ctx.Err(); err != nil {
			return err
		}
		locked := false
		err := d.j.DB.WithTx(ctx, db.TxOptions{Workspace: d.ws}, func(ctx context.Context, tx db.Tx) error {
			got, err := d.st.LockIssues(ctx, tx, d.ws, []uuid.UUID{id}) // the issue row FOR SHARE before the insert
			if err != nil || len(got) != 1 {
				return err
			}
			locked = true
			return d.st.EnsureSupport(ctx, tx, d.ws, []uuid.UUID{id})
		})
		var pe *pgconn.PgError
		switch {
		case err == nil && !locked:
			d.pending++ // the issue row cannot be locked by this role (hidden) or is gone: pending, never a silent success
		case err == nil:
			healed = append(healed, id)
		case errors.As(err, &pe) && pe.Code == "55P03":
			d.pending++
		default:
			return err
		}
		d.progress()
	}
	if len(healed) == 0 {
		return nil
	}
	left, err := d.retry(ctx, healed, size)
	*locked = append(*locked, left...)
	return err
}
