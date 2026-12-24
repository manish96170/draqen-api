package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// Job kinds, window and batch of the counters (RULE-70, F14 5.2 and 8.5).
const (
	RefreshKind        = "customer.counters_refresh"
	ReconcileKind      = "customer.counters_reconcile"
	RefreshDelay       = 5 * time.Second // the doc's 5 s coalescing window, as a delay
	ReconcileBatchSize = 500
)

// RefreshEnqueuer queues ONE customer.counters_refresh in the transaction of the consumer (the atomic-enqueue adapter is a lane A item: jobs.EnqueueKind needs
// a db.Tx, the consumer gets none). trigger is the id of the event; implementations use RefreshJobOpts so the keys stay as the design review fixed them.
type RefreshEnqueuer interface {
	Enqueue(ctx context.Context, ws, customerID uuid.UUID, trigger string) error
}

// HealthRecomputeEnqueuer queues the delayed health recompute that issue_sla.breached asks for (the health unit F14-U-11 is not built: fake only).
type HealthRecomputeEnqueuer interface {
	Enqueue(ctx context.Context, ws, customerID uuid.UUID, trigger string) error
}

// IssueCustomers resolves the customers of issues for events that do not carry one. It must read soft-deleted and merged-away issues as well.
type IssueCustomers interface {
	CustomersOfIssues(ctx context.Context, ws uuid.UUID, issues []uuid.UUID) ([]uuid.UUID, error)
}

// RefreshPayload is the payload of customer.counters_refresh; the workspace is the one of the job row.
type RefreshPayload struct {
	CustomerID uuid.UUID `json:"customer_id"`
}

// RefreshDedupeKey is per triggering event: a redelivery makes no second job, and a RUNNING refresh never swallows a later event.
func RefreshDedupeKey(ws, customerID uuid.UUID, trigger string) string {
	return RefreshKind + ":" + ws.String() + ":" + customerID.String() + ":" + trigger
}

// RefreshGroupKey serializes the refreshes of one customer.
func RefreshGroupKey(ws, customerID uuid.UUID) string {
	return RefreshKind + ":" + ws.String() + ":" + customerID.String()
}

// RefreshJobOpts are the options every RefreshEnqueuer adapter must use: one job per triggering event.
func RefreshJobOpts(ws, customerID uuid.UUID, trigger string) jobs.JobOpts {
	return jobs.JobOpts{DedupeKey: RefreshDedupeKey(ws, customerID, trigger), GroupKey: RefreshGroupKey(ws, customerID), Delay: RefreshDelay}
}
