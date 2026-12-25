package releases

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Consumer name and queue. The queue is routed in the catalogue for issue.created|updated|status_changed|completed|canceled and others, but NOT for
// issue.deleted, issue.restored, issue.security_level_changed, issue.merged (lane A: routing of those events to events-rollups); until then the
// reconcile (ReconcileVersions, for the planning.reconcile handler) repairs a counter those events moved.
const (
	RollupConsumerName  = "releases.version_counters"
	RollupConsumerQueue = "events-rollups"
)

// ErrBadRollup: the consumer or a job of the rollup is wired or called wrongly.
var ErrBadRollup = errors.New("releases: bad version rollup")

// RollupEnqueuer queues one recompute job for the versions of an event (RollupJobOpts keys). Nil: the consumer recomputes in its own transaction, which is
// what the module wires while the job_kinds seed has no kind for it.
type RollupEnqueuer interface {
	Enqueue(ctx context.Context, ws uuid.UUID, versions []uuid.UUID, trigger string) error
}

// BUILT, NOT REGISTERED: stored counters can only be maintained exactly once the platform provides an elevated (restricted-aware) issue read for system
// consumers; until then the LiveCounts fallback serves counts. The recompute fails closed meanwhile: restricted_count is a lower bound of the hidden
// restricted issues (see sqlRollupSet), so withLive never serves an undercount. Enabling it is the one call app.RegisterConsumer(NewRollupConsumer()) in
// Module.Register, together with the lane A items: job kind planning.version_rollup, catalogue routes of issue.deleted|restored|purged|
// security_level_changed|merged|moved|reopened|field_changed to events-rollups, and a planning.reconcile handler that calls ReconcileVersions.
//
// RollupConsumer keeps the stored counters of versions equal to the live fix links. Every handling RECOMPUTES from the links (never increments), so a
// redelivery, a replay and any order of events end on the same counters. It is a system consumer: it calls no authz-gated service, the workspace is the one
// of the event and the transaction, and a version id of a payload only counts when it is a live version of that workspace.
type RollupConsumer struct {
	Store   RollupStore
	Enqueue RollupEnqueuer
}

var _ events.Consumer = (*RollupConsumer)(nil)

func (*RollupConsumer) Name() string  { return RollupConsumerName }
func (*RollupConsumer) Queue() string { return RollupConsumerQueue }

// Handle ignores other event types. An unreadable payload is permanent; a store or enqueue error is returned so the dispatcher retries.
func (c *RollupConsumer) Handle(ctx context.Context, env events.Envelope) error {
	t, ok, err := Extract(env)
	if err != nil {
		return fmt.Errorf("%w: %w: %s", events.ErrPermanent, ErrBadRollup, env.Type)
	}
	if !ok {
		return nil
	}
	ti, inTx := db.TxInfoFrom(ctx)
	if c.Store == nil || env.ID == uuid.Nil || env.WorkspaceID == uuid.Nil || !inTx || ti.Q == nil {
		return ErrBadRollup // fail closed: never claim an event that cannot be applied
	}
	ids, err := c.Store.VersionsOf(ctx, ti.Q, env.WorkspaceID, t.Versions, t.Issues, MaxRollupVersions+1)
	if err != nil || len(ids) == 0 {
		return err
	}
	if len(ids) > MaxRollupVersions {
		slog.Warn("releases: version rollup: event touches more versions than the cap; the reconcile repairs the rest", "workspace_id", env.WorkspaceID, "event_type", env.Type, "cap", MaxRollupVersions)
		ids = ids[:MaxRollupVersions]
	}
	if c.Enqueue != nil {
		return c.Enqueue.Enqueue(ctx, env.WorkspaceID, ids, env.ID.String())
	}
	for _, id := range ids { // ascending id order: two events lock the versions in the same order
		if _, err = c.Store.Recompute(ctx, ti.Q, env.WorkspaceID, id); err != nil {
			return err
		}
	}
	return nil
}

// NewRollupConsumer is the consumer as the module would register it (recompute in the consumer transaction).
func NewRollupConsumer() *RollupConsumer { return &RollupConsumer{Store: PgRollups{}} }
