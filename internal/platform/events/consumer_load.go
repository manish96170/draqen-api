package events

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// draqen_app has no SELECT on outbox (data-model 01 4.5): a tenant envelope is read through ops.read_outbox_envelope, which answers only for the workspace
// of the transaction context, and an instance envelope (workspace NULL) through ops.system_outbox_envelope as the system role. The workspace comes from
// the job row, never from the payload reference.
const (
	loadEnvSQL    = `SELECT envelope, topics FROM ops.read_outbox_envelope($1, $2)`
	loadEnvSysSQL = `SELECT ops.system_outbox_envelope($1, $2), (SELECT topics FROM outbox WHERE id = $1 AND created_at = $2 AND workspace_id IS NULL)`
)

type envWire struct {
	ID          uuid.UUID `json:"id"`
	Type        string    `json:"type"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	Entity      struct {
		Type    string    `json:"type"`
		ID      uuid.UUID `json:"id"`
		Key     *string   `json:"key"`
		Version *int      `json:"version"`
	} `json:"entity"`
	OccurredAt time.Time       `json:"occurred_at"`
	ChainID    uuid.UUID       `json:"chain_id"`
	Depth      int             `json:"depth"`
	Payload    json.RawMessage `json:"payload"`
}

// loadEnvelope reads and checks the envelope of a reference for the consumer queue: the authoritative topics of the row must route to that queue
// (events.md 5.1: a nonapplicable consumer is never invoked), and the envelope must match the reference.
func loadEnvelope(ctx context.Context, tx db.Tx, ws uuid.UUID, queue string, r ref) (Envelope, error) {
	var raw []byte
	var topics []string
	var err error
	if ws == uuid.Nil {
		err = sqlRow(ctx, tx, loadEnvSysSQL, r.OutboxID, r.CreatedAt).Scan(&raw, &topics)
	} else {
		err = sqlRow(ctx, tx, loadEnvSQL, r.OutboxID, r.CreatedAt).Scan(&raw, &topics)
	}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && raw == nil {
		return Envelope{}, permanent("outbox row is gone")
	}
	if err != nil {
		return Envelope{}, failure("envelope load", err)
	}
	if !routesTo(topics, queue) {
		return Envelope{}, permanent("event does not route to this queue")
	}
	var w envWire
	if json.Unmarshal(raw, &w) != nil || w.ID != r.OutboxID || w.Type != r.Type || w.WorkspaceID != ws {
		return Envelope{}, permanent("envelope does not match its reference")
	}
	meta, err := decodeMeta(raw)
	if err != nil {
		return Envelope{}, permanent("envelope metadata is malformed")
	}
	e := Envelope{ID: w.ID, Type: w.Type, WorkspaceID: w.WorkspaceID, OccurredAt: w.OccurredAt, ChainID: w.ChainID, ChainDepth: w.Depth, Payload: w.Payload, Meta: meta}
	e.Entity = EntityRef{Type: w.Entity.Type, ID: w.Entity.ID, Version: w.Entity.Version}
	if w.Entity.Key != nil {
		e.Entity.Key = *w.Entity.Key
	}
	return e, nil
}

func routesTo(topics []string, queue string) bool {
	for _, t := range topics {
		if rt, err := RouteOf(t); err == nil && rt.Queue == queue {
			return true
		}
	}
	return false
}
