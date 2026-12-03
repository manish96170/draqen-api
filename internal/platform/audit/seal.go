// Package audit seals, anchors and verifies the per-workspace audit hash chain (data-model 06 12.1 to 12.3, DEC-2, DEC-3; F00-U64).
//
// audit.write (SQL, merged) is the only writer of audit_log and inserts rows unsealed. The Sealer runs as draqen_system, takes the head row of one
// workspace FOR UPDATE, and gives the oldest unsealed rows their workspace_seq, prev_hash, row_hash and sealed_at in batches of at most 5,000.
// The Anchorer writes the head of the sealed chain to the object store (Audit bucket) and records it in audit_anchors. The Verifier recomputes the
// chain from the rows and compares it with the anchors and, for a privileged caller, with the head. No Go name here is in a spec: every exported
// identifier is a proposal awaiting the owner.
package audit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// MaxBatch is the batch size of the spec (06 12.1).
const MaxBatch = 5000

// Config bounds one run. Zero values take the documented defaults; negative or oversized values are errors (fail closed).
type Config struct {
	BatchSize      int // rows per head lock and transaction, 1 to MaxBatch, default MaxBatch
	MaxBatches     int // batches per workspace and run, default 20
	MaxWorkspaces  int // workspaces per run, default 1000
	Placement      *tenancy.Placement
	Clock          clock.Clock
	WorkspaceError func(ws uuid.UUID, err error) // optional; a failing workspace never stops the others
}

// Result counts one run.
type Result struct{ Workspaces, Rows, Batches, Failed int }

// Sealer is the hourly job body (queue job kind of data-model 06; the job wiring is a later unit).
type Sealer struct {
	d   db.DB
	cfg Config
}

func normalize(c Config) (Config, error) {
	if c.BatchSize < 0 || c.BatchSize > MaxBatch || c.MaxBatches < 0 || c.MaxWorkspaces < 0 {
		return c, errors.New("audit: batch size must be 1 to 5000 and the limits non-negative")
	}
	if c.BatchSize == 0 {
		c.BatchSize = MaxBatch
	}
	if c.MaxBatches == 0 {
		c.MaxBatches = 20
	}
	if c.MaxWorkspaces == 0 {
		c.MaxWorkspaces = 1000
	}
	if c.Clock == nil {
		c.Clock = clock.System()
	}
	return c, nil
}

// NewSealer needs a database with a system pool.
func NewSealer(d db.DB, cfg Config) (*Sealer, error) {
	if d == nil {
		return nil, errors.New("audit: nil database")
	}
	c, err := normalize(cfg)
	if err != nil {
		return nil, err
	}
	return &Sealer{d: d, cfg: c}, nil
}

func sysTx(cfg Config) db.TxOptions {
	return db.TxOptions{System: true, Placement: cfg.Placement}
}

// Run seals the workspaces that have unsealed rows, oldest first. A workspace that fails (a head that does not match its rows, a row with no
// canonical form) is counted and reported and the chain of that workspace stays untouched; the others go on. It returns the first error.
func (s *Sealer) Run(ctx context.Context) (Result, error) {
	var ids []uuid.UUID
	err := s.d.WithTx(ctx, sysTx(s.cfg), func(ctx context.Context, tx db.Tx) error {
		ids = ids[:0]
		rows, err := tx.Query(ctx, qUnsealedWS, s.cfg.MaxWorkspaces)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil {
		return Result{}, err
	}
	var res Result
	var first error
	for _, ws := range ids {
		n, b, err := s.SealWorkspace(ctx, ws)
		res.Rows, res.Batches, res.Workspaces = res.Rows+n, res.Batches+b, res.Workspaces+1
		if err != nil {
			res.Failed++
			slog.WarnContext(ctx, "audit: sealing failed", "workspace", ws, "error", err)
			if s.cfg.WorkspaceError != nil {
				s.cfg.WorkspaceError(ws, err)
			}
			if first == nil {
				first = fmt.Errorf("workspace %s: %w", ws, err)
			}
			if ctx.Err() != nil {
				break
			}
		}
	}
	return res, first
}

// SealWorkspace seals up to MaxBatches batches of one workspace and returns the rows sealed and the batches committed.
func (s *Sealer) SealWorkspace(ctx context.Context, ws uuid.UUID) (rows, batches int, err error) {
	for range s.cfg.MaxBatches {
		var n int
		err = s.d.WithTx(ctx, sysTx(s.cfg), func(ctx context.Context, tx db.Tx) error {
			var e error
			n, e = s.sealBatch(ctx, tx, ws, s.cfg.Clock.Now())
			return e
		})
		if err != nil || n == 0 {
			return rows, batches, err
		}
		rows, batches = rows+n, batches+1
		if n < s.cfg.BatchSize {
			break
		}
	}
	return rows, batches, nil
}
