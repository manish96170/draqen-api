package customers

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// finish runs in the transaction of the empty read of a workspace rebase (RULE-56, RULE-57): the missing-rate notice (only for a truly missing rate; an
// overflow is reported separately), then the workspace-wide follow-ups, trigger fx_change, keyed by the logical trigger (this job's settings-version key).
func (j *RebaseJob) finish(ctx context.Context, tx db.Tx, ws uuid.UUID, st FXStored) error {
	t := st.Table
	missing, err := j.Store.FXMissing(ctx, tx, ws, t.Base, t.codes(), MaxMissingCurrencies)
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		if err = j.Notifier.MissingRates(ctx, tx, ws, missing, FXNoticeKey(ws), FXNoticeWindow); err != nil {
			return err
		}
	}
	payload := map[string]string{"trigger": "fx_change", "fx_version": t.Version()}
	return j.followUps(ctx, tx, ws, RebaseDedupeKey(ws, st.Version), payload)
}

// followUps queues demand_reconcile and, when health is enabled, health_recompute. The dedupe key is kind + the LOGICAL TRIGGER (never the content hash or
// a workspace-wide key), so a running follow-up cannot swallow a later trigger. The group key (kind:workspace) serializes overlapping runs of one kind per
// workspace in the queue; the handlers are idempotent readers of current data.
func (j *RebaseJob) followUps(ctx context.Context, tx db.Tx, ws uuid.UUID, trigger string, payload map[string]string) error {
	kinds := []string{DemandReconcileKind}
	if on, err := j.Store.HealthEnabled(ctx, tx, ws); err != nil {
		return err
	} else if on {
		kinds = append(kinds, HealthRecomputeKind)
	}
	for _, k := range kinds {
		if _, err := j.Enqueue(ctx, tx, k, payload, jobs.JobOpts{DedupeKey: k + ":" + trigger, GroupKey: k + ":" + ws.String()}); err != nil {
			return err
		}
	}
	return nil
}

// edit is the edit-mode job: no workspace scan, no FX lock. It dispatches the TARGETED follow-ups (trigger arr_change, customer_id in the payload) of the
// customer whose ARR write queued it; a customer deleted or gone meanwhile has nothing to do.
func (j *RebaseJob) edit(ctx context.Context, ws uuid.UUID, p RebasePayload) error {
	if p.CustomerID == uuid.Nil {
		return ErrBadRebase
	}
	return j.DB.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		live, err := j.Store.CustomerLive(ctx, tx, ws, p.CustomerID)
		if err != nil || !live {
			return err
		}
		payload := map[string]string{"trigger": "arr_change", "customer_id": p.CustomerID.String(), "fx_version": p.FXVersion}
		return j.followUps(ctx, tx, ws, EditRebaseKey(ws, p.CustomerID, p.CustomerVersion), payload)
	})
}
