package main

import (
	"context"
	"io"
	"os"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func TestBootMigrateStopsTheProcessOnFailureAndCleansTheEnvironment(t *testing.T) {
	calls := 0
	run := func(context.Context, migrate.UpParams) ([]migrate.Record, error) { calls++; return nil, nil }
	t.Setenv("MIGRATE_ON_BOOT", "true")
	t.Setenv("DB_MIGRATE_DSN", "d")
	t.Setenv("APP_RELEASE", "1.0.0")
	in := boot.Inputs{Out: io.Discard, Lookup: os.LookupEnv}
	if code := bootMigrate(context.Background(), in, run); code != 0 || calls != 1 {
		t.Fatalf("code %d calls %d", code, calls)
	}
	if _, ok := os.LookupEnv("DB_MIGRATE_DSN"); ok {
		t.Fatal("the runtime must not see the migration DSN")
	}
	if code := bootMigrate(context.Background(), in, run); code != 2 || calls != 1 {
		t.Fatalf("no DSN must stop the process: code %d", code)
	}
}
