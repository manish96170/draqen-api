package queue

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

// Life is a state transition of a claimed row, reported after it committed. Event is "started", "completed", "failed" (will retry)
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

// PGConfig is the additive configuration of NewPostgresWith (PGOpts is frozen). Every field is optional. Unapproved export, owner question.
type PGConfig struct {
	Lease     time.Duration // visibility timeout of a claim, default 5 min; Extend moves it
	ReapEvery time.Duration // reaper period inside Subscribe, default 30 s; 0 keeps the default, negative disables
	WorkerID  string        // prefix of the per-claim token; default "w"; never reused as a fence
	Metrics   obs.Metrics   // nil discards
	// Skip is the fairness hook (U47): workspaces whose rows are not claimed in this round. An error means nothing is claimed.
	Skip func(ctx context.Context, queue string) ([]uuid.UUID, error)
	// OnLife receives every committed transition; its error is counted, never retried.
	OnLife func(ctx context.Context, l Life) error
}

// PG is the Postgres queue adapter over the jobs table (data-model 06 9.1).
type PG struct {
	db   db.DB
	clk  clock.Clock
	opts PGOpts
	cfg  PGConfig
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
		cfg.Lease = 5 * time.Minute
	}
	if cfg.ReapEvery == 0 {
		cfg.ReapEvery = 30 * time.Second
	}
	if cfg.WorkerID == "" {
		cfg.WorkerID = "w"
	}
	return &PG{db: d, clk: clk, opts: opts, cfg: cfg}
}

func (p *PG) system() db.TxOptions { return db.TxOptions{System: true, Retry: 0} }

func (p *PG) count(ctx context.Context, name, queue string) {
	if p.cfg.Metrics != nil {
		p.cfg.Metrics.Count(ctx, name, 1, obs.Dim{Key: "queue", Value: queue})
	}
}
