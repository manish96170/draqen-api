package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/queue"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const enqueueSQL = `INSERT INTO jobs (id, workspace_id, queue, kind, payload, group_key, priority, run_at, idempotency_key,
  max_attempts, chain_id, chain_depth, request_id, requested_by_id, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT DO NOTHING RETURNING id`

const dedupeSQL = `SELECT id FROM jobs WHERE queue = $1 AND workspace_id IS NOT DISTINCT FROM $2 AND idempotency_key = $3
  AND state IN ('queued', 'running')`

func nilIf(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

// Enqueue inserts the jobs row in the caller's transaction: a rollback leaves no job (RULE-22). A repeated DedupeKey while the first job
// is queued or running returns that job's id. The workspace must be the transaction's; uuid.Nil in a tenant transaction means "this
// workspace", uuid.Nil in a System transaction is a system job. The chain id and depth of the caller ride on the row (the worker adds one).
func Enqueue(ctx context.Context, tx db.Tx, j Job) (uuid.UUID, error) {
	if tx == nil || j.Kind == "" || j.Priority < 0 || j.Priority > 9 {
		return uuid.Nil, fmt.Errorf("%w: kind, priority or delay", ErrBadJob)
	}
	ws, err := workspaceOf(ctx, j.Workspace)
	if err != nil {
		return uuid.Nil, err
	}
	raw, err := json.Marshal(j.Payload)
	if err != nil || len(raw) > queue.MaxPayload {
		return uuid.Nil, fmt.Errorf("%w: payload not marshalable or above %d bytes", ErrBadJob, queue.MaxPayload)
	}
	if j.Payload == nil {
		raw = []byte("{}")
	}
	k, err := LoadKind(ctx, tx, j.Kind)
	if err != nil {
		return uuid.Nil, err
	}
	if !k.Enabled {
		return uuid.Nil, fmt.Errorf("%w: %s", ErrKindDisabled, j.Kind)
	}
	q := j.Queue
	if q == "" {
		q = k.Queue
	}
	prio := j.Priority
	if prio == 0 {
		prio = 5
	}
	now := clock.From(ctx).Now().UTC()
	runAt := j.RunAt
	if runAt.IsZero() {
		runAt = now
	}
	by, meta := j.RequestedBy, reqctx.MetaFrom(ctx)
	if a, ok := reqctx.ActorFrom(ctx); ok && by == uuid.Nil {
		by = a.UserID
	}
	var id uuid.UUID
	err = rowSQL(ctx, tx, enqueueSQL, ids.New(), nilIf(ws), q, j.Kind, raw, nilStr(j.GroupKey), prio, runAt.UTC(), nilStr(j.DedupeKey),
		min(k.MaxAttempts, 5), nilIf(meta.ChainID), meta.ChainDepth, nilStr(meta.RequestID), nilIf(by), now).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) && j.DedupeKey != "" {
		err = rowSQL(ctx, tx, dedupeSQL, q, nilIf(ws), j.DedupeKey).Scan(&id)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("jobs: enqueue: %w", err)
	}
	return id, nil
}

func nilStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func workspaceOf(ctx context.Context, want uuid.UUID) (uuid.UUID, error) {
	ti, ok := db.TxInfoFrom(ctx)
	if !ok {
		return uuid.Nil, fmt.Errorf("%w: no transaction context (run inside db.WithTx)", ErrBadJob)
	}
	if ti.Workspace == uuid.Nil {
		return want, nil
	}
	if want != uuid.Nil && want != ti.Workspace {
		return uuid.Nil, fmt.Errorf("%w: workspace differs from the transaction workspace", ErrBadJob)
	}
	return ti.Workspace, nil
}

// EnqueueKind is the F10/F13/F15-style spelling of Enqueue.
func EnqueueKind(ctx context.Context, tx db.Tx, kind string, payload any, opts JobOpts) (uuid.UUID, error) {
	var runAt time.Time
	if opts.Delay < 0 {
		return uuid.Nil, fmt.Errorf("%w: negative delay", ErrBadJob)
	}
	if opts.Delay > 0 {
		runAt = clock.From(ctx).Now().Add(opts.Delay)
	}
	return Enqueue(ctx, tx, Job{Kind: kind, Payload: payload, RunAt: runAt, GroupKey: opts.GroupKey, DedupeKey: opts.DedupeKey, Priority: opts.Priority})
}

// GroupKey is the serialization group of one job kind in one workspace: kind + ":" + workspace. Set it as JobOpts.GroupKey (or Job.GroupKey) and the
// queue runs at most one job of the group at a time, oldest first (queue.groupGate); the group is already scoped to the queue and the workspace of the
// row, so the workspace part only makes the key readable and unique across workspaces in logs. A nil workspace gives the instance-wide group of the kind.
func GroupKey(kind string, workspace uuid.UUID) string {
	if workspace == uuid.Nil {
		return kind
	}
	return kind + ":" + workspace.String()
}

// Defer is the handler result "not now, and this attempt does not count" (queue.Defer): see there.
func Defer(until time.Time) error { return queue.Defer(until) }
