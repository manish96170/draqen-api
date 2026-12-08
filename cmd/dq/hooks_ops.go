//go:build ops

package main

import "github.com/manish96170/draqen-api/internal/platform/devtool"

// The ops build links the Postgres driver through migrate.Up (the one code path of U117) and the DSN host parser.
var (
	dbMigrate  devtool.MigrateFunc = runMigrate
	dbDSNHosts                     = dsnHosts
)
