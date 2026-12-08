package bootstrap

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// literalLibpq is independent of db.LibpqVars: removing a name there must fail this test.
var literalLibpq = []string{"PGHOST", "PGHOSTADDR", "PGPORT", "PGDATABASE", "PGUSER", "PGPASSWORD", "PGPASSFILE", "PGREQUIREAUTH", "PGCHANNELBINDING",
	"PGSERVICE", "PGSERVICEFILE", "PGOPTIONS", "PGAPPNAME", "PGSSLMODE", "PGREQUIRESSL", "PGSSLCOMPRESSION", "PGSSLCERT", "PGSSLKEY",
	"PGSSLROOTCERT", "PGSSLCRL", "PGSSLCRLDIR", "PGSSLSNI", "PGREQUIREPEER", "PGSSLMINPROTOCOLVERSION", "PGSSLMAXPROTOCOLVERSION",
	"PGMINPROTOCOLVERSION", "PGMAXPROTOCOLVERSION", "PGGSSENCMODE", "PGKRBSRVNAME", "PGGSSLIB", "PGCONNECT_TIMEOUT", "PGCLIENTENCODING",
	"PGTARGETSESSIONATTRS", "PGLOADBALANCEHOSTS", "PGSSLCERTMODE", "PGSSLPASSWORD", "PGTZ", "PGDATESTYLE", "PGGEQO", "PGSYSCONFDIR",
	"PGLOCALEDIR", "PGOAUTHCAFILE"}

func TestLoadRefusesEveryLibpqVariableInEveryRuntimeProfile(t *testing.T) {
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileTest, db.ProfileWorker, db.ProfileScheduler} {
		for _, k := range literalLibpq {
			kv := []string{"DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "QUEUE_MODE", "postgres", k, "owner"}
			if _, err := LoadFrom(env(kv...), p); err == nil || !strings.Contains(err.Error(), k) {
				t.Errorf("%s %s: %v", p, k, err)
			}
		}
	}
	if _, err := LoadFrom(env("DB_MIGRATE_DSN", dsn, "PGUSER", "owner"), db.ProfileMigrate); err != nil {
		t.Fatalf("the migrate profile keeps its own DSN handling: %v", err)
	}
}
