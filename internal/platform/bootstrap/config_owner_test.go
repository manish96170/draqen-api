package bootstrap

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func TestLoadRejectsTheOwnerDSNInEveryNonMigrateProfile(t *testing.T) {
	base := map[db.Profile][]string{db.ProfileAPI: {"DB_APP_DSN", dsn}, db.ProfileTest: {"DB_APP_DSN", dsn},
		db.ProfileWorker: {"DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn}, db.ProfileScheduler: {"DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn}}
	for p, kv := range base {
		if _, err := LoadFrom(env(append(append([]string{}, kv...), "QUEUE_MODE", "postgres")...), p); err != nil {
			t.Fatalf("%s: baseline must load: %v", p, err)
		}
		for _, k := range []string{"DB_MIGRATE_DSN", "DB_MIGRATE_DSN_SSM", "DB_MIGRATE_DSN_SECRET_ARN"} {
			_, err := LoadFrom(env(append(append([]string{}, kv...), k, "x", "QUEUE_MODE", "postgres")...), p)
			if err == nil || !strings.Contains(err.Error(), "DB_MIGRATE_DSN is not permitted for profile "+string(p)) {
				t.Errorf("%s with %s: err = %v", p, k, err)
			}
		}
	}
}

func TestLoadRefusesLibpqCredentialsInEveryRuntimeProfile(t *testing.T) {
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileTest, db.ProfileWorker, db.ProfileScheduler} {
		for _, k := range db.LibpqCredentialKeys {
			kv := []string{"DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "QUEUE_MODE", "postgres", k, "owner"}
			_, err := LoadFrom(env(kv...), p)
			if err == nil || !strings.Contains(err.Error(), k) {
				t.Errorf("%s %s: %v", p, k, err)
			}
		}
	}
	if _, err := LoadFrom(env("DB_MIGRATE_DSN", dsn, "PGUSER", "owner"), db.ProfileMigrate); err != nil {
		t.Fatalf("the migrate profile keeps its own DSN handling: %v", err)
	}
}
