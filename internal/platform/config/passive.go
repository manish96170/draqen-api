package config

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

const lastSnapshotSQL = `SELECT snapshot FROM config_versions WHERE workspace_id = $1 AND domain = $2 AND subject_id IS NOT DISTINCT FROM $3 ORDER BY version DESC LIMIT 1`

// Passive is the Domain of configuration that has no tables of its own yet: its live state is the last published snapshot of the subject (an empty
// object before the first), a document is valid when it is a JSON object, and Apply changes nothing and emits nothing (the engine still writes the
// version, bumps the epoch of the domain and emits config_version.published). Name is the domain, Entitlement the draft_publish key ("" for none).
type Passive struct{ Name_, Entitlement string }

var _ Domain = Passive{}

func (p Passive) Name() string           { return p.Name_ }
func (p Passive) EntitlementKey() string { return p.Entitlement }

func (p Passive) Snapshot(ctx context.Context, q db.Querier, ws uuid.UUID, s Subject) (json.RawMessage, error) {
	var snap json.RawMessage
	err := queryRow(ctx, q, lastSnapshotSQL, ws, s.Domain, nilIfZero(s.ID)).Scan(&snap)
	if errors.Is(err, pgx.ErrNoRows) {
		return json.RawMessage(`{}`), nil
	}
	return snap, err
}

func (p Passive) Validate(_ context.Context, _ db.Querier, _ uuid.UUID, _ Subject, doc json.RawMessage) (Validation, error) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(doc, &obj) != nil || obj == nil {
		return Validation{Errors: []Issue{{Path: "", Code: "config.not_object", Message: "the document is not a JSON object"}}}, nil
	}
	return Validation{OK: true}, nil
}

func (p Passive) Apply(context.Context, db.Tx, *events.Unit, uuid.UUID, Subject, json.RawMessage, json.RawMessage) (Applied, error) {
	return Applied{}, nil
}
