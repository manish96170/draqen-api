package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
)

// bootMigrate acts on MIGRATE_ON_BOOT before the plan is made. It returns the exit code (0 means go on); in.Lookup is replaced by one that no
// longer shows the migration DSN to the plan. A failure is reported and stops the process.
func bootMigrate(ctx context.Context, in *boot.Inputs, run boot.MigrateRun) int {
	lookup, err := boot.MigrateOnBoot(ctx, *in, run)
	if err != nil {
		return boot.FailStart(ctx, *in, &http.Client{}, "server: migrate on boot failed", err)
	}
	in.Lookup = lookup
	return 0
}
