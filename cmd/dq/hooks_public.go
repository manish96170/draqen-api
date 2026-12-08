//go:build !ops

package main

import "github.com/manish96170/draqen-api/internal/platform/devtool"

// The public build has no database driver: dq migrate answers "not wired into this binary" and dq dev --dsn is refused. Build with -tags ops
// (the internal operator build) for both.
var (
	dbMigrate  devtool.MigrateFunc
	dbDSNHosts func(string) ([]string, error)
)
