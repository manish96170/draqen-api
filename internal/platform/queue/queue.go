package queue

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// Life is a state transition of a claimed row, reported after it committed. Event is "started", "completed", "deferred" (re-queued by Defer, attempt returned), "failed" (will retry)
// or "dead". Err is a type name only, never a message (handler errors may carry personal data).
type Life struct {
	Event       string
	ID          uuid.UUID
	Queue, Kind string
	Workspace   uuid.UUID
	Attempt     int
	MaxAttempts int
	Meta        Trace
	Err         string
	Duration    time.Duration
}

// DefaultLease is the default claim lease. A queue that redelivers a job message (SQS) must have a visibility timeout of at least the lease, so a
// crashed claim has expired when its message comes back and the redelivery takes the job over instead of being acked as leased.
const DefaultLease = 5 * time.Minute

// PGConfig is the additive configuration of NewPostgresWith (PGOpts is frozen). Every field is optional. Unapproved export, owner question.
type PGConfig struct {
	Lease     time.Duration // visibility timeout of a claim, default 5 min; Extend moves it
	ReapEvery time.Duration // reaper period inside Subscribe, default 30 s; 0 keeps the default, negative disables
	WorkerID  string        // prefix of the per-claim token; default "w"; never reused as a fence
	Metrics   obs.Metrics   // nil discards
	// Skip is the fairness hook (U47): workspaces whose rows are not claimed in this round. An error means nothing is claimed.
	Skip func(ctx context.Context, queue string) ([]uuid.UUID, error)
	// OnLife runs INSIDE the transaction of a state transition, after the job.* and DLQ events were staged, with the same tx: an error
	// rolls the transition back. It is an extension point for tests and extra bookkeeping; the events themselves are never optional.
	OnLife func(ctx context.Context, tx db.Tx, l Life) error
	// MaxDeferAge bounds total deferral (Defer): see DefaultMaxDeferAge. Zero keeps the default.
	MaxDeferAge time.Duration
	// Placement binds the adapter to one database (F00 16.1 rule 5, ADR-013): every transaction it opens carries it. Nil is right for
	// tenancy.mode = single_db; a routed DB without it makes Subscribe, Reap and Publish fail with db.ErrNoPlacement at the first call.
	Placement *tenancy.Placement
	// Placements resolves the placement of a message's workspace for an out-of-transaction Publish; it falls back to Placement.
	Placements tenancy.Resolver

	allowBroadSystemRole bool // set only by the dbtest-tagged TestModeBroadSystemRole
}

// PG is the Postgres queue adapter over the jobs table (data-model 06 9.1).
type PG struct {
	db    db.DB
	clk   clock.Clock
	opts  PGOpts
	cfg   PGConfig
	ready roleGate
	// readyByID caches the gate of RunByID (the claim-by-id function), kept apart so the container paths never depend on it.
	readyByID roleGate
}

var _ Queue = (*PG)(nil)

// NewPostgres uses the jobs table with SELECT ... FOR UPDATE SKIP LOCKED.
func NewPostgres(d db.DB, clk clock.Clock, opts PGOpts) Queue {
	return NewPostgresWith(d, clk, opts, PGConfig{})
}

// NewPostgresWith is NewPostgres with the additive configuration.
func NewPostgresWith(d db.DB, clk clock.Clock, opts PGOpts, cfg PGConfig) *PG {
	if opts.IdleBackoff <= 0 {
		opts.IdleBackoff = 200 * time.Millisecond
	}
	if cfg.Lease <= 0 {
		cfg.Lease = DefaultLease
	}
	if cfg.ReapEvery == 0 {
		cfg.ReapEvery = 30 * time.Second
	}
	if cfg.WorkerID == "" {
		cfg.WorkerID = "w"
	}
	return &PG{db: d, clk: clk, opts: opts, cfg: cfg}
}

func (p *PG) system() db.TxOptions {
	return db.TxOptions{System: true, Retry: 0, Placement: p.cfg.Placement}
}

// tenant is a transaction of the app role with the workspace context of ws (SET via app.set_context by db.WithTx).
func (p *PG) tenant(ws uuid.UUID) db.TxOptions {
	return db.TxOptions{Workspace: ws, Placement: p.cfg.Placement}
}

func (p *PG) count(ctx context.Context, name, queue string) {
	if p.cfg.Metrics != nil {
		p.cfg.Metrics.Count(ctx, name, 1, obs.Dim{Key: "queue", Value: queue})
	}
}
