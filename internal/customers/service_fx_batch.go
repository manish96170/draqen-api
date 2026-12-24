package customers

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

type batchResult struct {
	n, bad, left int
	last         bool
}

// batch is one transaction under the SHARED FX lock (a table save waits for it, and it never sees a half-saved table). It reads the CURRENT table; when the
// payload names another version it does nothing and ends the run. Else it converts one batch; the batch that finds no row left is the last: the
// missing-rate notice and the workspace follow-ups are done in that same transaction. The overflow count is a local of the closure, handed back only when
// the transaction committed, so a rolled back or retried batch is never counted.
func (j *RebaseJob) batch(ctx context.Context, ws uuid.UUID, want RebasePayload) (res batchResult, err error) {
	var r batchResult
	err = j.DB.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		r = batchResult{}
		return j.batchTx(ctx, tx, ws, want, &r)
	})
	if err != nil {
		return batchResult{last: true, left: r.left}, err
	}
	return r, nil
}

func (j *RebaseJob) batchTx(ctx context.Context, tx db.Tx, ws uuid.UUID, want RebasePayload, r *batchResult) error {
	if err := j.Store.LockFXShared(ctx, tx, ws); err != nil {
		return err
	}
	st, err := j.FX.LoadFX(ctx, tx, ws, false)
	if err != nil {
		return err
	}
	ver := st.Table.Version()
	if want.SettingsVersion != 0 && want.SettingsVersion != st.Version || want.FXVersion != "" && want.FXVersion != ver {
		r.last = true
		return nil
	}
	rows, err := j.Store.RebaseBatch(ctx, tx, ws, ver, j.Batch)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		r.last = true
		if r.left, err = j.Store.RebasePending(ctx, tx, ws, ver); err != nil {
			return err
		}
		if r.left > 0 {
			return fmt.Errorf("%w (%d rows)", ErrRebaseRetryLater, r.left)
		}
		return j.finish(ctx, tx, ws, st)
	}
	ids, bases := make([]uuid.UUID, len(rows)), make([]*int64, len(rows))
	for i, x := range rows {
		ids[i] = x.ID
		base, out, err := ConvertOutcome(st.Table, x.ARRCents, x.Currency)
		if err != nil {
			return err
		}
		bases[i] = base
		if out == ConvOverflow {
			r.bad++
		}
	}
	r.n = len(rows)
	return j.Store.RebaseApply(ctx, tx, ws, ver, ids, bases)
}
