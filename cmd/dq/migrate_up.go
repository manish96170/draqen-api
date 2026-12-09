//go:build ops

package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/manish96170/draqen-api/internal/platform/devtool"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// runMigrate runs the F00 8.6 runner (`dq migrate up|down|status|repair|new|partitions`) with the DSN from DB_MIGRATE_DSN. A usage error of the runner
// is reported as a dq usage error (exit 2).
func runMigrate(ctx context.Context, getenv func(string) string, args []string) error {
	err := migrate.CLI{Getenv: getenv, Out: os.Stdout}.Run(ctx, args)
	if errors.Is(err, migrate.ErrUsage) {
		return fmt.Errorf("%w: %v", devtool.ErrUsage, err)
	}
	return err
}
