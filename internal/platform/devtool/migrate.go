package devtool

import (
	"context"
	"fmt"
)

// MigrateFunc runs the migration CLI with the given environment lookup (dq dev adds the dev DSN to it).
type MigrateFunc func(ctx context.Context, getenv func(string) string, args []string) error

// migrate hands over to the migration runner (internal/platform/migrate, F00 8.6). cmd/dq injects migrate.CLI.Run so this package keeps
// no database driver; the DSN comes from DB_MIGRATE_DSN.
func (e Env) migrate(ctx context.Context, args []string) error {
	if e.Migrate == nil {
		return fmt.Errorf("%w: dq migrate is not wired into this binary", ErrOpen)
	}
	return e.Migrate(ctx, e.Getenv, args)
}
