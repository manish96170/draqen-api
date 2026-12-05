package main

import (
	"context"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// runMigrate runs the F00 8.6 runner (`dq migrate up|down|status|repair|new`) with the DSN from DB_MIGRATE_DSN.
func runMigrate(ctx context.Context, getenv func(string) string, args []string) error {
	return migrate.CLI{Getenv: getenv, Out: os.Stdout}.Run(ctx, args)
}
