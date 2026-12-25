package releases

import (
	"bytes"
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ReconcileBatch is the size of one reconcile page; each page is one transaction, a version one statement.
const ReconcileBatch = 200

func sortedIDs(ids []uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(out)
}

// RecomputeVersion is the on-demand entry point: one tenant transaction that recomputes one version from its live links. It reports whether a counter
// changed. A missing or deleted version is false and no error.
func RecomputeVersion(ctx context.Context, h db.DB, st RollupStore, ws, version uuid.UUID) (changed bool, err error) {
	err = h.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) (err error) {
		changed, err = st.Recompute(ctx, tx, ws, version)
		return err
	})
	return changed, err
}

// ReconcileVersions recomputes every live version of the workspace in keyset pages (the hourly repair of drift: events that were never routed to the
// consumer, a payload without the previous versions). It returns how many versions changed. Idempotent; a crash reruns from the start.
func ReconcileVersions(ctx context.Context, h db.DB, st RollupStore, ws uuid.UUID) (changed int, err error) {
	for after := uuid.Nil; ; {
		if err = ctx.Err(); err != nil {
			return changed, err
		}
		var ids []uuid.UUID
		err = h.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
			if ids, err = st.Page(ctx, tx, ws, after, ReconcileBatch); err != nil {
				return err
			}
			for _, id := range ids {
				c, err := st.Recompute(ctx, tx, ws, id)
				if err != nil {
					return err
				}
				if c {
					changed++
				}
			}
			return nil
		})
		if err != nil || len(ids) < ReconcileBatch {
			return changed, err
		}
		after = ids[len(ids)-1]
	}
}
