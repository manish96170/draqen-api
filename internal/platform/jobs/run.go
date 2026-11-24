package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

var ErrNoHandler = errors.New("jobs: no handler registered for this kind")

// Runner turns queue deliveries into handler calls. Handle is a queue.Handler.
type Runner struct {
	Reg   *Reg
	DB    db.DB
	Clock clock.Clock
	// Placement is the database this runner serves (multi_db; nil for single_db); it rides on every transaction the runner opens.
	Placement *tenancy.Placement
	// Lease is how far Heartbeat and Progress push the claim out (default 5 min).
	Lease time.Duration
}

func origin(kind string, id uuid.UUID) reqctx.Origin {
	switch p, _, _ := strings.Cut(kind, "."); p {
	case "rules":
		return reqctx.Origin{Type: "rule", RefID: id}
	case "import":
		return reqctx.Origin{Type: "import", RefID: id}
	case "sync":
		return reqctx.Origin{Type: "sync", RefID: id}
	}
	return reqctx.Origin{Type: "system", RefID: id}
}

// Handle runs the registered handler of d.Kind. Fail closed: a kind that cannot be read, is disabled or has no handler is an error (the
// delivery is retried and finally dead), never a silent ack. The handler's context carries the ForJob actor (member type internal, the
// requester as run-as, never the original member type) and a chain whose depth is the enqueuer's plus one (RULE-23).
func (r *Runner) Handle(ctx context.Context, d queue.Delivery) error {
	if !r.Reg.Sealed() {
		return ErrRegistryOpen
	}
	h, ok := r.Reg.Lookup(d.Kind)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNoHandler, d.Kind)
	}
	var k Kind
	if err := r.DB.WithTx(ctx, db.TxOptions{System: true, ReadOnly: true, Placement: r.Placement}, func(ctx context.Context, tx db.Tx) (err error) {
		k, err = LoadKind(ctx, tx, d.Kind)
		return err
	}); err != nil {
		return err
	}
	if !k.Enabled {
		return fmt.Errorf("%w: %s", ErrKindDisabled, d.Kind)
	}
	id, _ := uuid.Parse(d.ID)
	parent := &reqctx.Meta{RequestID: d.Meta.RequestID, ChainID: d.Meta.ChainID, ChainDepth: d.Meta.ChainDepth, Clock: r.Clock}
	if parent.ChainID == uuid.Nil {
		parent.ChainID = ids.New()
	}
	actor, meta := reqctx.ForJob(d.WorkspaceID, d.Meta.RequestedBy, origin(d.Kind, id), parent)
	ctx = reqctx.WithActor(reqctx.WithMeta(ctx, meta), actor)
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if k.Timeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, k.Timeout)
		defer stop()
	}
	return h(ctx, Run{ID: id, Kind: d.Kind, Workspace: d.WorkspaceID, Payload: d.Payload, Attempt: d.Attempt,
		Progress:  func(_, _ int) { r.beat(d, cancel) },
		Heartbeat: func() { r.beat(d, cancel) }})
}

// beat extends the claim; a lost claim cancels the handler's context so a stale worker stops writing.
func (r *Runner) beat(d queue.Delivery, cancel context.CancelCauseFunc) {
	lease := r.Lease
	if lease <= 0 {
		lease = 5 * time.Minute
	}
	if err := d.Extend(lease); errors.Is(err, queue.ErrLeaseLost) {
		cancel(err)
	}
}
