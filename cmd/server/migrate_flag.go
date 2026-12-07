package main

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
)

// bootMigrate acts on MIGRATE_ON_BOOT before the plan is made and returns the exit code (0 means go on). The owner DSN is read for this
// step only: MigrateOnBoot removes it from the process environment, so the plan (which refuses it) and the runtime never see it. A failure is
// reported and stops the process.
func bootMigrate(ctx context.Context, in boot.Inputs, run boot.MigrateRun) int {
	if err := boot.MigrateOnBoot(ctx, in, run); err != nil {
		return boot.FailStart(ctx, in, &http.Client{}, "server: migrate on boot failed", err)
	}
	return 0
}
