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

// A tenant envelope is read as draqen_app under the workspace context (RLS); an instance envelope (workspace NULL) only through the definer
// function of RelayContract. The workspace comes from the job row, never from the payload reference.
const (
	loadEnvSQL    = `SELECT envelope FROM outbox WHERE id = $1 AND created_at = $2 AND workspace_id = $3`
	loadEnvSysSQL = `SELECT ops.system_outbox_envelope($1, $2)`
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

func loadEnvelope(ctx context.Context, tx db.Tx, ws uuid.UUID, r ref) (Envelope, error) {
	var raw []byte
	var err error
	if ws == uuid.Nil {
		err = sqlRow(ctx, tx, loadEnvSysSQL, r.OutboxID, r.CreatedAt).Scan(&raw)
	} else {
		err = sqlRow(ctx, tx, loadEnvSQL, r.OutboxID, r.CreatedAt, ws).Scan(&raw)
	}
	if errors.Is(err, pgx.ErrNoRows) || err == nil && raw == nil {
		return Envelope{}, permanent("outbox row is gone")
	}
	if err != nil {
		return Envelope{}, failure("envelope load", err)
	}
	var w envWire
	if json.Unmarshal(raw, &w) != nil || w.ID != r.OutboxID || w.Type != r.Type || w.WorkspaceID != ws {
		return Envelope{}, permanent("envelope does not match its reference")
	}
	e := Envelope{ID: w.ID, Type: w.Type, WorkspaceID: w.WorkspaceID, OccurredAt: w.OccurredAt, ChainID: w.ChainID, ChainDepth: w.Depth, Payload: w.Payload}
	e.Entity = EntityRef{Type: w.Entity.Type, ID: w.Entity.ID, Version: w.Entity.Version}
	if w.Entity.Key != nil {
		e.Entity.Key = *w.Entity.Key
	}
	return e, nil
}
