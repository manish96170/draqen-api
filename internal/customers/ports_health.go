package customers

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/jobs"
)

// Health job constants (F14 8.3, RULE-33). HealthRecomputeKind is declared with the FX follow-ups.
const (
	HealthBatchSize     = 500
	HealthEventDelay    = 10 * time.Minute
	HealthModeWorkspace = "workspace"
	HealthModeCustomer  = "customer"
	HealthModeClear     = "clear"
	HealthRetryPasses   = 1
)

// HealthNotifier raises the system_notice of a band crossing to the customer's owner (NT of customer.health_changed). The real notifier belongs to the
// notifications module (lane A): the module has only a fake. It runs in the batch transaction; dedupeKey is the event key.
type HealthNotifier interface {
	BandChanged(ctx context.Context, tx db.Tx, ws, customer, owner uuid.UUID, previous, band string, dedupeKey string) error
}

// HealthJobDedupeKey is per triggering event: per-event delayed processing, NOT a true 10-minute coalescing (a fenced debounce is a lane A item, QD-14
// style): every event queues its own job 10 minutes out and a run recomputes from current data, so extra jobs are cheap and a running one never swallows
// a later event.
func HealthJobDedupeKey(ws, customer uuid.UUID, trigger string) string {
	return HealthRecomputeKind + ":" + ws.String() + ":" + customer.String() + ":" + trigger
}

// HealthGroupKey serializes the recomputes of one customer.
func HealthGroupKey(ws, customer uuid.UUID) string {
	return HealthRecomputeKind + ":" + ws.String() + ":" + customer.String()
}

// HealthJobOpts are the options every HealthRecomputeEnqueuer adapter must use for an event-driven recompute (RULE-33: delay 10 minutes).
func HealthJobOpts(ws, customer uuid.UUID, trigger string) jobs.JobOpts {
	return jobs.JobOpts{DedupeKey: HealthJobDedupeKey(ws, customer, trigger), GroupKey: HealthGroupKey(ws, customer), Delay: HealthEventDelay}
}

// HealthPayloadFor is the payload an event-driven enqueue carries.
func HealthPayloadFor(customer uuid.UUID, trigger string) HealthPayload {
	return HealthPayload{Mode: HealthModeCustomer, CustomerID: customer, Trigger: trigger}
}
