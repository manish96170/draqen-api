package draft

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Drafts is the subset of config.Engine the service uses (config.Service implements it). Open creates the shared draft from the live snapshot of
// the domain plug-in (F06-05) when none is open.
type Drafts interface {
	Open(ctx context.Context, tx db.Tx, s config.Subject, by uuid.UUID) (config.Draft, error)
	Save(ctx context.Context, tx db.Tx, id uuid.UUID, doc json.RawMessage, expectedVersion int, by uuid.UUID) (config.Draft, error)
}

// Live reads what ops need to know about the published workflow: which statuses exist live and which deletion plans are completed.
type Live interface {
	PublishedStatuses(ctx context.Context, q db.Querier, ws, workflow uuid.UUID) (map[uuid.UUID]bool, error)
	CompletedPlans(ctx context.Context, q db.Querier, ws, workflow uuid.UUID) (map[uuid.UUID]uuid.UUID, error) // plan id -> status id
}
