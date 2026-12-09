package devtool

import (
	"context"
	"fmt"
	"slices"
)

// MigrateFunc runs the migration CLI with the given environment lookup.
type MigrateFunc func(ctx context.Context, getenv func(string) string, args []string) error

const migrateUsage = "usage: dq migrate up [-contract] | partitions | down -yes [-n N] | status | repair | new <module> <name> [-phase expand|contract]  (flags: -dir, -release; DSN from DB_MIGRATE_DSN)"

// migrate hands over to the migration runner (internal/platform/migrate, F00 8.6). cmd/dq injects migrate.CLI.Run so this package keeps no
// database driver; the DSN comes from DB_MIGRATE_DSN only (dq migrate has no dev defaults). Production is forward-only: outside dev, local
// and test only up, partitions (the owner partition job), status and new (a local scaffold) run; down, repair and anything else are refused before any connection is made.
func (e Env) migrate(ctx context.Context, args []string) error {
	if slices.Contains(args, "-h") || slices.Contains(args, "--help") || slices.Contains(args, "-help") {
		_, _ = fmt.Fprintln(e.Stdout, migrateUsage)
		return nil
	}
	if len(args) > 0 && !slices.Contains([]string{"up", "status", "new", "partitions"}, args[0]) {
		if err := e.guardStage("migrate " + args[0]); err != nil {
			return err
		}
	}
	if e.Migrate == nil {
		return fmt.Errorf("%w: dq migrate is not wired into this binary", ErrOpen)
	}
	return e.Migrate(ctx, e.Getenv, args)
}
