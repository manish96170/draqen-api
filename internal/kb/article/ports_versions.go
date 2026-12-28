// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// VersionStore is the read side of the version history. Every call runs on the querier of a tenant transaction and names ws.
type VersionStore interface {
	// LiveArticle reads the creator and owner of a live article (deleted ones are not found): the scope of the draft-view check.
	LiveArticle(ctx context.Context, q db.Querier, ws, id uuid.UUID) (Article, error)
	// ListVersions returns up to limit rows of the article, newest first, below version number before (0: from the newest). No bodies.
	ListVersions(ctx context.Context, q db.Querier, ws, article uuid.UUID, before, limit int) ([]Version, error)
	// GetVersion reads one version with its body; VersionNotFound when the article has no such number.
	GetVersion(ctx context.Context, q db.Querier, ws, article uuid.UUID, no int) (Version, error)
	// InsertRestored writes a new draft row (version_no = max + 1) with the title, summary, machine flag and source pointer of version
	// `from` (which must belong to the article: else VersionNotFound), the given (normalised) body, the category and audience of the article head and the actor as author. The review state is empty.
	InsertRestored(ctx context.Context, q db.Querier, ws, article, from, id uuid.UUID, author, category *uuid.UUID, audience kb.Audience, body Body) error
}
