package usage

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// txRunner is db.DB itself (not a narrower interface of this package): db.WithTx is the one call the lockorder lint knows opens a fresh
// transaction, so its callback is analysed as its own transaction and a background flush is not an unprovable goroutine.
type txRunner = db.DB

// PgSink is the Postgres Sink over usage_counters. Upsert runs one transaction per workspace (tenant context of that workspace); a receipt
// row (idempotency_keys, scope usage.flush, key = Batch) commits with the counters, so a retry of a batch whose commit was ambiguous, or
// that failed after some workspaces committed, counts each workspace once. With WithThresholds the threshold crossings of the touched rules
// (usage_events row and the usage.limit_* event of a staged events.Unit) commit in that same transaction: counters, receipt and event
// land together or not at all, and a replay of an applied batch repeats none of them.
type PgSink struct {
	r    txRunner
	clk  clock.Clock
	tx   bool
	deps events.Deps
}

var _ Sink = (*PgSink)(nil)

// PgOption configures a PgSink.
type PgOption func(*PgSink)

// WithClock sets the clock that ages batches (tests).
func WithClock(c clock.Clock) PgOption { return func(s *PgSink) { s.clk = c } }

// WithCrossings makes the sink stage the threshold crossings in the counter transaction. The Buffered meter, which owns the rules and the
// entitlement limits, reads the limits before the flush and hands the touched rules to the sink through the context (crossSpecs); an
// unreadable limit fails the flush (rows kept), an unlimited one stages nothing. A Sink used directly (Upsert without that context) stages
// nothing. deps are the event dependencies (catalogue) of the background flush: its context is not a request context, so they are
// injected here and validated at construction instead of relying on a process-wide events.Configure.
func WithCrossings(deps events.Deps) PgOption { return func(s *PgSink) { s.tx, s.deps = true, deps } }

func NewPgSink(r txRunner, opts ...PgOption) (*PgSink, error) {
	if isNil(r) {
		return nil, errors.New("usage: PgSink needs a txRunner")
	}
	s := &PgSink{r: r, clk: clock.System()}
	for _, o := range opts {
		o(s)
	}
	if s.tx && s.deps.Catalogue == nil {
		return nil, errors.New("usage: WithCrossings needs events.Deps with a Catalogue")
	}
	return s, nil
}

// InTxThresholds reports that this sink stages crossings itself (the Buffered meter then needs no Notifier).
func (s *PgSink) InTxThresholds() bool { return s.tx }

// ErrBatchExpired: the batch is older than MaxBatchAge; its receipt may be gone, so applying it could count it twice. The meter discards it
// and counts usage_batch_expired.
var ErrBatchExpired = errors.New("usage: batch older than the receipt retention, refused (it could be counted twice)")

func (s *PgSink) batchExpired(batch string) bool {
	id, err := uuid.Parse(batch)
	if err != nil || id.Version() != 7 {
		return false
	}
	sec, nsec := id.Time().UnixTime()
	return s.clk.Now().Sub(time.Unix(sec, nsec)) > MaxBatchAge
}

const (
	receiptScope = "usage.flush"
	maxBatchLen  = 255
	// MaxBatchAge is the oldest batch (by the UUIDv7 time in its id) the sink still accepts: below ReceiptRetentionDays, so a batch whose
	// receipt could have been purged is refused (ErrBatchExpired) instead of being counted a second time.
	MaxBatchAge = 30 * 24 * time.Hour
	// ReceiptRetentionDays is how long a batch receipt outlives its flush: far beyond the 10 minute idempotency purge and any in-process
	// retry horizon, so a replay of an ambiguous batch is recognised. A batch kept unresolved longer than this (the process holds it in
	// memory only) would count twice; the guarantee is "replay within the retention".
	ReceiptRetentionDays = 35
)

func (s *PgSink) Upsert(ctx context.Context, rows []Row) error {
	if len(rows) == 0 {
		return nil
	}
	groups, err := group(rows)
	if err != nil {
		return err
	}
	// The flush is its own transaction: a request fence on the caller's context (db.WithTxFence) must neither run here nor mark a request
	// claim applied by a separately committed effect.
	ctx = db.WithoutTxFence(ctx)
	for _, g := range groups {
		if s.batchExpired(g.batch) {
			return ErrBatchExpired
		}
	}
	if s.tx {
		ctx = events.WithDeps(ctx, s.deps)
	}
	for _, g := range groups {
		specs := specsFrom(ctx, g.ws)
		err := s.r.WithTx(ctx, db.TxOptions{Workspace: g.ws}, func(ctx context.Context, tx db.Tx) error { return s.applyGroup(ctx, tx, g, specs) })
		if err != nil {
			return err
		}
	}
	return nil
}

// Applied reports whether the batch has a receipt for ws, i.e. its counters (and crossings) are committed.
func (s *PgSink) Applied(ctx context.Context, ws uuid.UUID, batch string) (bool, error) {
	var ok bool
	err := s.r.WithTx(db.WithoutTxFence(ctx), db.TxOptions{Workspace: ws, ReadOnly: true}, func(ctx context.Context, tx db.Tx) error {
		return scanSQL(ctx, tx, `SELECT EXISTS (SELECT 1 FROM idempotency_keys WHERE workspace_id = $1 AND credential_ref = 'system'
			AND scope = $2 AND key = $3)`, []any{ws, receiptScope, batch}, &ok)
	})
	return ok, err
}

func (s *PgSink) applyGroup(ctx context.Context, tx db.Tx, g wsGroup, specs []crossSpec) error {
	h := hashRows(g.rows)
	var stored []byte
	err := scanSQL(ctx, tx, `INSERT INTO idempotency_keys (workspace_id, credential_ref, scope, key, request_hash, state, applied, expires_at)
		VALUES ($1, 'system', $2, $3, $4, 'completed', true, now() + make_interval(days => $5)) ON CONFLICT DO NOTHING RETURNING request_hash`,
		[]any{g.ws, receiptScope, g.batch, h, ReceiptRetentionDays}, &stored)
	if errors.Is(err, pgx.ErrNoRows) { // applied before: the same content is a replay, other content is a reused id (refused)
		var same bool
		if err := scanSQL(ctx, tx, `SELECT request_hash = $4 FROM idempotency_keys
			WHERE workspace_id = $1 AND credential_ref = 'system' AND scope = $2 AND key = $3`, []any{g.ws, receiptScope, g.batch, h}, &same); err != nil {
			return err
		}
		if !same {
			return errors.New("usage: batch id reused with different rows")
		}
		return nil
	}
	if err != nil {
		return err
	}
	var m, p, d, k []string
	var v []int64
	for _, r := range g.rows {
		m, p, d, k, v = append(m, r.Metric), append(p, r.Period.Format("2006-01-02")), append(d, r.Dimension), append(k, r.Kind), append(v, r.Value)
	}
	if err := execSQL(ctx, tx, upsertSQL, g.ws, m, p, d, k, v); err != nil {
		return err
	}
	return stageCrossings(ctx, tx, g.ws, specs)
}

const upsertSQL = `INSERT INTO usage_counters (workspace_id, metric, period_start, dimension, kind, value)
SELECT $1, m, p::date, d, k, v FROM unnest($2::text[], $3::text[], $4::text[], $5::text[], $6::bigint[]) AS t(m, p, d, k, v)
ON CONFLICT (workspace_id, metric, period_start, dimension) DO UPDATE SET last_flushed_at = now(), value = CASE
  WHEN usage_counters.kind = 'gauge' THEN EXCLUDED.value
  WHEN EXCLUDED.value > 9223372036854775807 - usage_counters.value THEN 9223372036854775807
  ELSE usage_counters.value + EXCLUDED.value END`
