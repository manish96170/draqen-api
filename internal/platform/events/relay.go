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
}

// Publisher sends messages. The Postgres adapter inserts jobs rows into the transaction found in ctx (db.TxInfoFrom), so publish and mark
// are atomic; a network adapter (SQS) sends and the mark follows (at-least-once, RULE-11). An error means no message is known to be sent.
type Publisher interface {
	Publish(ctx context.Context, msgs ...Dispatch) error
}

// RelayConfig: DB and Publisher are required, the rest has defaults. Construct with keyed fields.
type RelayConfig struct {
	DB        db.DB
	Publisher Publisher
	Clock     clock.Clock
	Metrics   obs.Metrics
	Placement *tenancy.Placement
	Name      string        // outbox_relay_state row, default "outbox"
	Batch     int           // rows per workspace transaction, default 100
	PerPass   int           // workspaces per pass, default 50
	Idle      time.Duration // wait when idle, default 1 s
	Backoff   time.Duration // first retry delay of a failed row, default 1 s, doubled per attempt
	MaxBack   time.Duration // cap, default 5 min (F00 8.9)
	LagAlert  time.Duration // unrelayed age that raises system.outbox_lag_alert, default 10 min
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
}

var _ Relay = (*PGRelay)(nil)

func NewRelay(c RelayConfig) (*PGRelay, error) {
	if c.DB == nil || c.Publisher == nil {
		return nil, errRelayConfig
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
	return &PGRelay{cfg: c, kick: make(chan struct{}, 1)}, nil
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

// Sweep relays every row older than olderThan (tick-outbox, 5 s) until none is left or ctx ends, and returns how many were relayed.
// An error is returned with the count so far, never hidden behind a zero.
func (r *PGRelay) Sweep(ctx context.Context, olderThan time.Duration) (int, error) {
	if err := r.gate.admit(ctx, r.cfg.DB, db.TxOptions{Placement: r.cfg.Placement}); err != nil {
		return 0, err
	}
	total := 0
	for ctx.Err() == nil {
		n, err := r.pass(ctx, olderThan)
		total += n
		if err != nil || n == 0 {
			return total, err
		}
	}
	return total, ctx.Err()
}
