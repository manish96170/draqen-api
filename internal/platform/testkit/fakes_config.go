package testkit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// ConfigEngine is a no-op engine.
type ConfigEngine struct{}

func (ConfigEngine) Open(_ context.Context, _ db.Tx, s config.Subject, _ uuid.UUID) (config.Draft, error) {
	return config.Draft{Subject: s, Status: "open"}, nil
}

func (ConfigEngine) Save(_ context.Context, _ db.Tx, id uuid.UUID, doc json.RawMessage, v int, _ uuid.UUID) (config.Draft, error) {
	return config.Draft{ID: id, Version: v + 1, Document: doc, Status: "open"}, nil
}

func (ConfigEngine) Validate(context.Context, db.Tx, uuid.UUID) (config.Validation, error) {
	return config.Validation{OK: true}, nil
}

func (ConfigEngine) Publish(context.Context, db.Tx, uuid.UUID, string, uuid.UUID) (config.Version, error) {
	return config.Version{Number: 1}, nil
}

func (ConfigEngine) Discard(context.Context, db.Tx, uuid.UUID, uuid.UUID) error { return nil }

func (ConfigEngine) Restore(_ context.Context, _ db.Tx, s config.Subject, _ int, _ uuid.UUID) (config.Draft, error) {
	return config.Draft{Subject: s}, nil
}

func (ConfigEngine) Rebase(context.Context, db.Tx, uuid.UUID) (config.Draft, []config.Conflict, error) {
	return config.Draft{}, nil, nil
}

func (ConfigEngine) Resolve(_ context.Context, _ db.Tx, id uuid.UUID, _ uuid.UUID, _ uuid.UUID) (config.Draft, error) {
	return config.Draft{ID: id, Status: "open"}, nil
}

func (ConfigEngine) DirectPublish(context.Context, db.Tx, config.Subject, json.RawMessage, uuid.UUID) (config.Version, error) {
	return config.Version{Number: 1}, nil
}

// ConfigDomain is a trivial Domain named Name.
type ConfigDomain struct{ Name_ string }

func (d *ConfigDomain) Name() string { return d.Name_ }

func (d *ConfigDomain) Snapshot(context.Context, db.Querier, uuid.UUID, config.Subject) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}

func (d *ConfigDomain) Validate(context.Context, db.Querier, uuid.UUID, config.Subject, json.RawMessage) (config.Validation, error) {
	return config.Validation{OK: true}, nil
}

func (d *ConfigDomain) Apply(context.Context, db.Tx, *events.Unit, uuid.UUID, config.Subject, json.RawMessage, json.RawMessage) (config.Applied, error) {
	return config.Applied{}, nil
}

func (d *ConfigDomain) EntitlementKey() string { return "draft_publish" }
