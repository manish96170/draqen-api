package settings

import (
	"context"
	"io/fs"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const stub = "settings: not implemented (F00-U20)"

// Load merges internal/<module>/settings/*.json; a duplicate key across modules fails boot; defaults are validated against the schema.
func Load(fsys ...fs.FS) (Registry, error) { panic(stub) }

// Get is the typed read; value_type must match T (boot-time lint).
func Get[T any](ctx context.Context, s Service, q db.Querier, ws uuid.UUID, key Key, c Context) (T, error) {
	panic(stub)
}
