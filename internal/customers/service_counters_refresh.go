package customers

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// RefreshJob is customer.counters_refresh (F14 8.5, RULE-70): it recomputes open_issue_count and breached_open_count of ONE customer from the issue tables
// (index ix_issues_cust_cat). It is a derived recompute: it emits no event, writes no change row and does not bump customers.version (the touch trigger
// moves updated_at). It always recomputes from CURRENT data, so extra jobs are cheap and a repeat changes nothing. Not registered (lane A item).
type RefreshJob struct{ DB db.DB }

// RefreshCustomer is one READ COMMITTED transaction: the customer row lock (SKIP LOCKED), then the recompute in a later statement. A missing or deleted
// customer is a quiet RefreshMissing; a locked row is RefreshLocked (the caller decides to retry).
func RefreshCustomer(ctx context.Context, h db.DB, ws, customerID uuid.UUID) (res RefreshResult, err error) {
	err = h.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		res, err = refreshTx(ctx, tx, ws, customerID)
		return err
	})
	return res, err
}

// Run is the jobs.Func; the workspace is the one of the job row, never of the payload.
func (j RefreshJob) Run(ctx context.Context, run jobs.Run) error {
	var p RefreshPayload
	if run.Workspace == uuid.Nil || j.DB == nil || json.Unmarshal(run.Payload, &p) != nil || p.CustomerID == uuid.Nil {
		return ErrBadCounters
	}
	res, err := RefreshCustomer(ctx, j.DB, run.Workspace, p.CustomerID)
	if err == nil && res == RefreshLocked {
		slog.Warn("customers: counters_refresh: customer row is locked; the job will retry", "workspace_id", run.Workspace, "job_kind", RefreshKind, "attempt", run.Attempt)
		return ErrRefreshRetryLater
	}
	return err
}
