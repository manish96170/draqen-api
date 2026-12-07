package main

import (
	"context"
	"io"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func TestBootMigrateStopsTheProcessOnFailureAndHidesTheDSN(t *testing.T) {
	calls := 0
	run := func(context.Context, migrate.UpParams) ([]migrate.Record, error) { calls++; return nil, nil }
	in := boot.Inputs{Out: io.Discard, Lookup: bootest.Env("MIGRATE_ON_BOOT", "true", "DB_MIGRATE_DSN", "d", "APP_RELEASE", "1.0.0")}
	if code := bootMigrate(context.Background(), &in, run); code != 0 || calls != 1 {
		t.Fatalf("code %d calls %d", code, calls)
	}
	if _, ok := in.Lookup("DB_MIGRATE_DSN"); ok {
		t.Fatal("the plan must not see the migration DSN")
	}
	bad := boot.Inputs{Out: io.Discard, Lookup: bootest.Env("MIGRATE_ON_BOOT", "true")}
	if code := bootMigrate(context.Background(), &bad, run); code != 2 || calls != 1 {
		t.Fatalf("code %d", code)
	}
}
