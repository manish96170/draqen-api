// kb:authoring

package category

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// BumpVersion raises kb_categories.version by one (a scope change is a change of the row for expected_version and the event key).
func (PgStore) BumpVersion(ctx context.Context, q db.Querier, ws, id uuid.UUID) (v int, err error) {
	err = q.QueryRow(ctx, sqlBumpVersion, ws, id).Scan(&v)
	return v, missing(err)
}
