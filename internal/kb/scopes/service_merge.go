// kb:authoring

package scopes

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// MergePage is the number of source rows locked and rewritten per round trip.
const MergePage = 500

// ErrMergeRetry is returned when a concurrent writer stored a scope row of the target customer between the check and the move (unique
// violation of kb_audience_scopes). Nothing is committed by this function: the caller's transaction rolls back and the delivery is retried, and
// the retry sees the new row and drops the source row.
var ErrMergeRetry = errors.New("scopes: concurrent scope write, retry the merge")

// MergeResult counts what a rewrite did: Moved rows now name the target customer, Dropped rows were removed because the same target already had
// a row of the target customer (the target wins; a UNIQUE key allows one).
type MergeResult struct{ Moved, Dropped int }

// RewriteCustomer is the data step of the customer.merged consumer (kb-scopes, registered by lane A): in workspace ws every scope row of type
// customer that names source now names target. It runs in the caller's tenant transaction q, is idempotent (a second run finds no source row and
// does nothing, also after a crash and a redelivery) and touches only scope rows of type customer; tier scopes and the articles and categories
// themselves are not locked or written, so no version bump and no event come from it.
//
// Locks: scope rows only. Source rows are locked FOR UPDATE in id order a page at a time, then the target rows of the same targets in id order.
// The article and category writers (SetScopes) hold the row of their article or category and then only the scope rows of that one target, so
// the only possible cycle is two writers on the scope rows of one target in opposite order; PostgreSQL resolves it (40P01) and db.WithTx runs the
// transaction again. A writer that inserts the target row after the check makes the move fail with ErrMergeRetry.
// A row stored for the source after this ran (a writer that validated the customer before the merge committed) is not rewritten: it dangles,
// fails closed in the reader (matches no viewer) and is fixed by the next run. customer.merge_reverted does not split rows back: the target
// keeps what it received. customer_tier.archived keeps its rows (D-F13-6): nothing to do.
func RewriteCustomer(ctx context.Context, q db.Querier, ws, source, target uuid.UUID) (MergeResult, error) {
	return RewriteCustomerBatch(ctx, q, ws, source, target, MergePage)
}

// RewriteCustomerBatch is RewriteCustomer with a page size (a page below 1 is MergePage).
func RewriteCustomerBatch(ctx context.Context, q db.Querier, ws, source, target uuid.UUID, page int) (MergeResult, error) {
	var res MergeResult
	if page < 1 {
		page = MergePage
	}
	if ws == uuid.Nil || source == uuid.Nil || target == uuid.Nil {
		return res, errors.New("scopes: workspace, source and target customer are required")
	}
	if source == target {
		return res, nil
	}
	after := uuid.Nil
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		ids, targets, err := mergePage(ctx, q, ws, source, after, page)
		if err != nil {
			return res, err
		}
		if len(ids) == 0 {
			return res, nil
		}
		dropped, moved, err := mergeApply(ctx, q, ws, source, target, ids, targets)
		if err != nil {
			return res, mergeError(err)
		}
		res.Dropped, res.Moved = res.Dropped+dropped, res.Moved+moved
		after = ids[len(ids)-1]
	}
}

func mergeError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.TableName == "kb_audience_scopes" {
		return ErrMergeRetry
	}
	return err
}
