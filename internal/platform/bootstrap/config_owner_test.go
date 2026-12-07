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
