package events

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// DispatchKind is the jobs.kind of a relayed event (job_kinds seed `event.dispatch`).
const DispatchKind = "event.dispatch"

// Dispatch is one message of the relay. Package queue imports events, so the relay talks to a port with its own types; the adapter lives in
// events/eventqueue. Payload is a reference ({v, outbox_id, created_at, type}), never the envelope: the relay does not read it.
type Dispatch struct {
	Queue     string
	Workspace uuid.UUID // Nil for an instance event
	Payload   json.RawMessage
	GroupKey  string // outbox ordering key, only for grouped queues
	DedupeKey string // outbox id and queue: a republish of a still-queued message is a no-op
	// Position of the event: (SyncID, Seq, CreatedMicros) in lexicographic order (SyncID is 0 for an instance event, which then orders by
	// CreatedMicros). The relay lock is a transaction lock: a relay that lost its connection while a network send was in flight can be
	// overtaken. A fenced transport therefore keeps, per (Workspace, Queue), the highest accepted position and rejects a lower one; an equal
	// position is accepted only for the same DedupeKey (an idempotent resend). Different queues of one event share a position and are fenced apart.
	SyncID        int64
	Seq           int
	CreatedMicros int64
}

// ErrUnsafePublisher: the Publisher states none of the delivery modes, so ordered at-least-once relaying is not guaranteed.
var ErrUnsafePublisher = errors.New("events: publisher must be atomic with the relay transaction or fenced by position (DeliveryMode)")

const (
	ModeAtomic = "atomic" // publish joins the relay transaction and commits or rolls back with the mark (needs a publisher the relay's role may write through)
	// ModeDeduped: at least once. The Postgres jobs rows of a workspace are inserted by draqen_app in a transaction of their own (the system role that
	// marks may insert instance jobs only), committed before the mark. A failure between the two republishes, and the dedupe key (outbox id and queue)
	// makes that a no-op while the job is queued. A fence before the tenant commit aborts it when the system transaction (the lock holder) is gone.
	ModeDeduped = "deduped"
	ModeFenced  = "fenced" // the transport enforces the Dispatch position fence
)

// ModePublisher is implemented by every Publisher the relay accepts. A network publisher without a fence must not be used.
type ModePublisher interface {
	Publisher
	DeliveryMode() string
}

// Publisher sends messages. The Postgres adapter inserts jobs rows into the transaction found in ctx (db.TxInfoFrom): the tenant's own transaction for a
// workspace, so publish and mark are at least once with dedupe (ModeDeduped); a network adapter (SQS) sends and the mark follows (at-least-once, RULE-11). An error means no message is known to be sent.
type Publisher interface {
	Publish(ctx context.Context, msgs ...Dispatch) error
}

// RelayConfig: DB and Publisher are required, the rest has defaults. Construct with keyed fields.
type RelayConfig struct {
	DB         db.DB
	Publisher  Publisher
	Clock      clock.Clock
	Metrics    obs.Metrics
	Placement  *tenancy.Placement
	Name       string        // outbox_relay_state row, default "outbox"
	Batch      int           // rows per workspace transaction, default 100
	PerPass    int           // workspaces per pass, default 50
	Idle       time.Duration // wait when idle, default 1 s
	Backoff    time.Duration // first retry delay of a failed row, default 1 s, doubled per attempt
	MaxBack    time.Duration // cap, default 5 min (F00 8.9)
	LagAlert   time.Duration // unrelayed age that raises system.outbox_lag_alert, default 10 min
	FenceLease time.Duration // ModeFencedPG: how long a dead holder blocks a scope, default 30 s
}

var errRelayConfig = errors.New("events: relay needs DB and Publisher")

// PGRelay is the outbox relay over Postgres (events.md 1.2). Safe for concurrent use; two relays on one database keep the per-workspace
// order because a workspace is relayed under a transaction-scoped advisory lock (no session lock, pooler safe).
type PGRelay struct {
	cfg    RelayConfig
	gate   roleGate
	kick   chan struct{}
	mu     sync.Mutex
	cursor uuid.UUID // workspace id the next pass starts after (round robin: a blocked workspace cannot starve the others)
	health time.Time
	ack    AckPublisher // set for ModeFencedPG
}

var _ Relay = (*PGRelay)(nil)

func NewRelay(c RelayConfig) (*PGRelay, error) {
	if c.DB == nil || c.Publisher == nil {
		return nil, errRelayConfig
	}
	ack, err := checkMode(c.Publisher)
	if err != nil {
		return nil, err
	}
	def := func(p *time.Duration, d time.Duration) {
		if *p <= 0 {
			*p = d
		}
	}
	def(&c.Idle, time.Second)
	def(&c.Backoff, time.Second)
	def(&c.MaxBack, 5*time.Minute)
	def(&c.LagAlert, 10*time.Minute)
	def(&c.FenceLease, 30*time.Second)
	if c.Batch <= 0 {
		c.Batch = 100
	}
	if c.PerPass <= 0 {
		c.PerPass = 50
	}
	if c.Name == "" {
		c.Name = "outbox"
	}
	if c.Clock == nil {
		c.Clock = clock.System()
	}
	return &PGRelay{cfg: c, kick: make(chan struct{}, 1), ack: ack}, nil
}

// Kick wakes the loop after a commit (best effort, never for correctness: the sweeper finds every row).
func (r *PGRelay) Kick() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

func (r *PGRelay) count(ctx context.Context, name string, v float64) {
	if r.cfg.Metrics != nil {
		r.cfg.Metrics.Count(ctx, name, v)
	}
}

// Run relays until ctx ends (nil then); it refuses to start unless the roles meet RelayContract. A failed pass is counted and retried after
// the idle wait, never mistaken for an empty outbox.
func (r *PGRelay) Run(ctx context.Context) error {
	if err := r.gate.admit(ctx, r.cfg.DB, db.TxOptions{Placement: r.cfg.Placement}); err != nil {
		return err
	}
	for ctx.Err() == nil {
		n, err := r.pass(ctx, 0)
		if err != nil {
			r.count(ctx, "relay_errors_total", 1)
		}
		r.count(ctx, "relay_relayed_total", float64(n))
		r.healthTick(ctx, n)
		if n > 0 && err == nil {
			continue
		}
		t := time.NewTimer(r.cfg.Idle)
		select {
		case <-ctx.Done():
		case <-r.kick:
		case <-t.C:
		}
		t.Stop()
	}
	return nil
}
