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

// RewriteCustomer is the data step of the customer.merged consumer (kb-scopes; lane A registers the handler and must treat ErrMergeRetry like a
// retryable failure, as with 40P01): in workspace ws every scope row of type customer that names source now names the live customer the source
// was merged into. target is the target of the event and must be on the merge chain of source (customers.merged_into_customer_id, at most 8
// hops, cycle safe); the rows go to the END of the chain, so A->B then B->C, or B->C then A->B, both leave every row on C. When source is not
// merged away (the merge was undone), or target is not on its chain (a stale or redelivered event), nothing is moved. It runs in the caller's
// tenant transaction q, is idempotent (a second run finds no source row, also after a crash or a concurrent redelivery) and touches only scope rows
// of type customer; tier scopes and the articles and categories themselves are not locked or written, so no version bump and no event come from it.
//
// Locks: scope rows only. Source rows are locked FOR UPDATE in id order a page at a time, then the destination rows of the same targets in id
// order. The article and category writers (SetScopes) hold the row of their article or category and then only the scope rows of that one target.
// A merge and an Apply (SetScopes) can lock scope rows of one target in opposite order (the merge: source row, then destination row; Apply: its
// delete, then its insert); PostgreSQL ends it with 40P01 for one of them and db.WithTx runs that transaction again. The source customer row is
// locked FOR SHARE first, so a merge undo waits; the destination must be live (a deleted one receives nothing: no-op).
// Two merges into the same destination whose pages overlap can lock destination rows in opposite order across pages: PostgreSQL resolves it
// (40P01), db.WithTx runs the transaction again, and nothing is committed by the loser. A writer that inserts the destination row after the
// check makes the move fail with ErrMergeRetry (rolled back, redelivery drops the source row).
// A row stored for the source after this ran (a writer that validated the customer before the merge committed) is not rewritten by this run: it
// dangles, fails closed in the reader (matches no viewer) and is fixed by a redelivery or the next merge event. customer.merge_reverted does not
// split rows back: the destination keeps what it received. customer_tier.archived keeps its rows (D-F13-6): nothing to do.
func RewriteCustomer(ctx context.Context, q db.Querier, ws, source, target uuid.UUID) (MergeResult, error) {
	return RewriteCustomerBatch(ctx, q, ws, source, target, MergePage)
}

// maxPasses bounds the confirming passes: under READ COMMITTED a page query with FOR UPDATE and LIMIT can return fewer rows (even none) than exist
// when a row it waited for was changed by a concurrent writer, so the walk is repeated until a pass finds nothing.
const maxPasses = 3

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
	dest, ok, err := mergeDestination(ctx, q, ws, source, target)
	if err != nil || !ok {
		return res, err
	}
	for pass := 0; pass < maxPasses; pass++ {
		n, err := mergePass(ctx, q, ws, source, dest, page, &res)
		if err != nil {
			return res, err
		}
		if n == 0 {
			// an empty page does not prove the end: with LIMIT and FOR UPDATE under READ COMMITTED a page can come back empty when its row was changed meanwhile
			more, err := sourceRemains(ctx, q, ws, source)
			if err != nil || !more {
				return res, err
			}
		}
	}
	return res, ErrMergeRetry
}

// mergePass walks the source rows by id cursor and returns how many it handled.
func mergePass(ctx context.Context, q db.Querier, ws, source, dest uuid.UUID, page int, res *MergeResult) (int, error) {
	after, total := uuid.Nil, 0
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		ids, targets, err := mergePage(ctx, q, ws, source, after, page)
		if err != nil || len(ids) == 0 {
			return total, err
		}
		dropped, moved, err := mergeApply(ctx, q, ws, source, dest, ids, targets)
		if err != nil {
			return total, mergeError(err)
		}
		res.Dropped, res.Moved = res.Dropped+dropped, res.Moved+moved
		total += len(ids)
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
