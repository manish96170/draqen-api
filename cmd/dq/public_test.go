//go:build !ops

package main

import (
	"context"
	"io"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/devtool"
)

func TestPublicBuildWiresNoDatabaseHooks(t *testing.T) {
	if dbMigrate != nil || dbDSNHosts != nil {
		t.Fatal("the public dq must not wire migrate or the DSN parser (F28-U19, B52-5)")
	}
	e := devtool.Env{Stdout: io.Discard, Stderr: io.Discard, Getenv: func(string) string { return "" }, Migrate: dbMigrate, DSNHosts: dbDSNHosts}
	if code := devtool.Main(context.Background(), e, []string{"migrate", "status"}); code == 0 {
		t.Fatal("migrate must not run in the public build")
	}
}
