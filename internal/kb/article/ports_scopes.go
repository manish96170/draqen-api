// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// ScopeStore is the article side of the audience scopes; the scope rows themselves are read and written by internal/kb/scopes.
type ScopeStore interface {
	// BumpVersion raises kb_articles.version by one (a scope change is a change of the row for expected_version and the event key) and returns it.
	BumpVersion(ctx context.Context, q db.Querier, ws, id uuid.UUID) (int, error)
	// ScopeLabels returns the display names of the given scopes (the customer name or the tier name); an unknown id has no entry.
	ScopeLabels(ctx context.Context, q db.Querier, ws uuid.UUID, rows []kb.Scope) (map[uuid.UUID]string, error)
}
