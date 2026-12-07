package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ErrPermanent marks a failure no retry can fix (malformed or forged reference, row gone, no consumer): the adapter acks it as dead (DLQ).
var ErrPermanent = errors.New("events: permanent dispatch failure")

// PayloadResolver fetches a spilled payload (Envelope.Meta.PayloadRef) under the tenant authorization of ws. An error that wraps ErrPayloadGone
// (erased object) is permanent; any other is retried.
type PayloadResolver func(ctx context.Context, ws uuid.UUID, ref string) (json.RawMessage, error)

// ErrPayloadGone marks a spilled payload that no longer exists.
var ErrPayloadGone = errors.New("events: spilled payload is gone")

// DispatcherConfig: DB and a Registry are required; consumers are fixed when boot seals the registry (no injectable membership). A spilled payload needs Resolve, else its delivery is
// refused and retried (never delivered with the inline placeholder).
type DispatcherConfig struct {
	DB        db.DB
	Metrics   obs.Metrics
	Placement *tenancy.Placement
	Registry  *ConsumerRegistry
	Resolve   PayloadResolver
	// OnCatchUp is told, after the delivery was handled and never instead of it, that the stream may have a gap; it may call Dispatcher.CatchUp (stateless: it
	// re-reads the durable state of the stream, so a signal is only a request to look). A catch-up cannot restore strict handler order (it runs after the newer
	// event was handled) and only guarantees that no relayed event is missed.
	OnCatchUp func(ctx context.Context, s CatchUpSignal)
	// Limiter bounds the catch-up passes that run at once against one database pool, abandoned ones included. The composition root builds ONE per pool
	// (NewCatchUpLimiter) and injects it into every Dispatcher on that pool; dispatchers do not find each other. MaxCatchUps sizes the private limiter (default 2) that a
	// Dispatcher without an injected one creates for itself, which bounds only that dispatcher. Keep the limit well below the pool size: a hung handler holds a connection.
	Limiter     *CatchUpLimiter
	MaxCatchUps int
	// PassBudget is how long one pass reads before it stops between pages and resumes at its durable cursor on the next call (default 20 s). A pass always reads one page.
	PassBudget time.Duration
	Clock      clock.Clock // default clock.System(): paces the gap retries
}

// Dispatcher runs the consumers of a queue for one relayed event: per consumer one transaction that claims the inbox, loads the envelope as
// the tenant role and calls Handle, so a failing handler rolls the claim back and the redelivery runs it again. Handlers run inside that
// transaction (ctx carries it, db.TxInfoFrom): keep them short, and enqueue a job for slow external work.
type Dispatcher struct {
	cfg     DispatcherConfig
	gate    roleGate
	store   catchStore
	lim     atomic.Pointer[CatchUpLimiter]
	deliver func(ctx context.Context, queue string, ws uuid.UUID, kind string, payload []byte) error // Deliver; a seam for the catch-up tests
}

func NewDispatcher(c DispatcherConfig) (*Dispatcher, error) {
	if c.DB == nil {
		return nil, errors.New("events: dispatcher needs a DB")
	}
	if c.Registry == nil {
		return nil, errors.New("events: dispatcher needs a ConsumerRegistry")
	}
	if c.Clock == nil {
		c.Clock = clock.System()
	}
	d := &Dispatcher{cfg: c, store: pgCatchStore{db: c.DB, placement: c.Placement}}
	d.deliver = d.Deliver
	return d, nil
}

func permanent(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrPermanent}, a...)...)
}

// Deliver handles one message of a queue (kind, workspace and payload as stored by the relay). Transient failures are plain errors.
func (d *Dispatcher) Deliver(ctx context.Context, queue string, ws uuid.UUID, kind string, payload []byte) error {
	var r ref
	if kind != DispatchKind || json.Unmarshal(payload, &r) != nil || r.V != 1 || r.OutboxID == uuid.Nil || r.CreatedAt.IsZero() {
		return permanent("not a dispatch message")
	}
	if !d.cfg.Registry.Sealed() {
		return errors.New("events: consumer registry is not sealed yet (boot in progress), retry")
	}
	cs := d.cfg.Registry.For(queue)
	if len(cs) == 0 {
		return permanent("no consumer registered for queue %s", queue)
	}
	if err := d.gate.admit(ctx, d.cfg.DB, db.TxOptions{Placement: d.cfg.Placement}); err != nil {
		return err
	}
	var transient, final []error
	for _, c := range cs {
		err := d.runOne(ctx, queue, c, ws, r)
		switch {
		case err == nil:
		case errors.Is(err, ErrPermanent):
			final = append(final, err)
		default:
			transient = append(transient, err)
		}
	}
	if len(transient) > 0 {
		return errors.Join(transient...)
	}
	d.hint(ctx, queue, ws, r.Pos)
	return errors.Join(final...)
}

// IsPermanent reports whether err is a failure of Deliver that no retry can fix.
func IsPermanent(err error) bool { return errors.Is(err, ErrPermanent) }
