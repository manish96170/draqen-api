package publish_test

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// fakeEngine records the calls of the service; Restore returns the snapshot of the version asked for.
type fakeEngine struct {
	published []uuid.UUID
	direct    []json.RawMessage
	restored  []int
	outcome   config.Outcome
	snap      map[int]json.RawMessage
	err       error
}

func (e *fakeEngine) Publish(_ context.Context, _ db.Tx, id uuid.UUID, _ string, _ uuid.UUID) (config.Version, error) {
	e.published = append(e.published, id)
	return config.Version{ID: id, Number: 3, Outcome: e.outcome}, e.err
}

func (e *fakeEngine) DirectPublish(_ context.Context, _ db.Tx, _ config.Subject, doc json.RawMessage, _ uuid.UUID) (config.Version, error) {
	e.direct = append(e.direct, doc)
	return config.Version{ID: id(60), Number: 4}, e.err
}

func (e *fakeEngine) Restore(_ context.Context, _ db.Tx, _ config.Subject, n int, _ uuid.UUID) (config.Draft, error) {
	e.restored = append(e.restored, n)
	return config.Draft{ID: id(61), Document: e.snap[n], Version: 1}, e.err
}

type fakeLive struct{}

func (fakeLive) PublishedStatuses(context.Context, db.Querier, uuid.UUID, uuid.UUID) (map[uuid.UUID]bool, error) {
	return map[uuid.UUID]bool{id(1): true, id(2): true, id(3): true, id(4): true}, nil
}

func (fakeLive) CompletedPlans(context.Context, db.Querier, uuid.UUID, uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	return map[uuid.UUID]uuid.UUID{}, nil
}
