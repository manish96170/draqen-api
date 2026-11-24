package queue

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

// insertSQL: max_attempts comes from job_kinds and never exceeds 5 (G13); a duplicate (queue, workspace, dedupe key) while queued or
// running is a no-op (the unique index of 06 9.1), never an error.
const insertSQL = `INSERT INTO jobs (id, workspace_id, queue, kind, payload, group_key, run_at, idempotency_key, max_attempts,
  chain_id, chain_depth, request_id, requested_by_id, created_at)
SELECT $1, $2, $3, $4, $5, $6, $7, $8, LEAST(coalesce((SELECT k.max_attempts FROM job_kinds k WHERE k.key = $4), 5), 5),
  $9, $10, $11, $12, $13
ON CONFLICT DO NOTHING`

func nilUUID(u uuid.UUID) any {
	if u == uuid.Nil {
		return nil
	}
	return u
}

func nilStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (p *PG) validate(m Message) error {
	switch {
	case m.Queue == "" || m.Kind == "":
		return fmt.Errorf("%w: queue and kind are required", ErrBadMessage)
	case len(m.Payload) > MaxPayload:
		return fmt.Errorf("%w: payload above %d bytes", ErrBadMessage, MaxPayload)
	case m.Delay < 0 || m.Meta.ChainDepth < 0:
		return fmt.Errorf("%w: negative delay or chain depth", ErrBadMessage)
	}
	return nil
}

// Publish inserts one jobs row per message. Inside a db.WithTx callback (the relay) the rows join that transaction, so publish and
// mark are atomic and a rollback leaves nothing. Outside one, each workspace's rows are written by draqen_app in a transaction with that
// workspace's context (all or nothing per workspace; a batch spanning workspaces is one transaction each); messages without a workspace
// (system jobs) use a System transaction. The activation gate (role contract) must pass first.
func (p *PG) Publish(ctx context.Context, msgs ...Message) error {
	for _, m := range msgs {
		if err := p.validate(m); err != nil {
			return err
		}
	}
	if ti, ok := db.TxInfoFrom(ctx); ok && ti.Q != nil {
		return p.insert(ctx, ti.Q, ti.Workspace, msgs)
	}
	if err := p.admit(ctx); err != nil {
		return err
	}
	var order []uuid.UUID
	by := map[uuid.UUID][]Message{}
	for _, m := range msgs {
		if _, seen := by[m.WorkspaceID]; !seen {
			order = append(order, m.WorkspaceID)
		}
		by[m.WorkspaceID] = append(by[m.WorkspaceID], m)
	}
	for _, ws := range order {
		if err := p.publishWorkspace(ctx, ws, by[ws]); err != nil {
			return err
		}
	}
	return nil
}

func (p *PG) publishWorkspace(ctx context.Context, ws uuid.UUID, msgs []Message) error {
	opts := p.system()
	if ws != uuid.Nil {
		opts = p.tenant(ws)
		if p.cfg.Placements != nil {
			pl, err := p.cfg.Placements.Resolve(ctx, ws)
			if err != nil {
				return fmt.Errorf("queue: publish: %w", err)
			}
			opts.Placement = &pl
		}
	}
	return p.db.WithTx(ctx, opts, func(ctx context.Context, tx db.Tx) error { return p.insert(ctx, tx, uuid.Nil, msgs) })
}

func (p *PG) insert(ctx context.Context, q db.Querier, txWS uuid.UUID, msgs []Message) error {
	now := p.clk.Now().UTC()
	for _, m := range msgs {
		if txWS != uuid.Nil && m.WorkspaceID != txWS {
			return fmt.Errorf("%w: workspace differs from the transaction workspace", ErrBadMessage)
		}
		payload := m.Payload
		if len(payload) == 0 {
			payload = []byte("{}")
		}
		_, err := execSQL(ctx, q, insertSQL, ids.New(), nilUUID(m.WorkspaceID), m.Queue, m.Kind, payload, nilStr(m.GroupKey),
			now.Add(m.Delay), nilStr(m.DedupeKey), nilUUID(m.Meta.ChainID), m.Meta.ChainDepth, nilStr(m.Meta.RequestID),
			nilUUID(m.Meta.RequestedBy), now)
		if err != nil {
			return fmt.Errorf("queue: publish: %w", err)
		}
	}
	return nil
}
