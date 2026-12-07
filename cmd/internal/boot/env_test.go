package boot

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var ownerVars = []string{"DB_MIGRATE_DSN", "DB_MIGRATE_DSN_SSM", "DB_MIGRATE_DSN_SECRET_ARN"}

func TestRuntimeViewsNeverReturnTheOwnerDSNExceptForMigrate(t *testing.T) {
	kv := []string{"HTTP_ADDR", ":1"}
	for _, k := range ownerVars {
		kv = append(kv, k, "secret")
	}
	l := bootest.Env(kv...)
	get := func(k string) string { v, _ := l(k); return v }
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileWorker, db.ProfileScheduler, db.ProfileTest} {
		rl, rg := RuntimeLookup(l, p), RuntimeGetenv(get, p)
		for _, k := range ownerVars {
			if v, ok := rl(k); ok || v != "" || rg(k) != "" {
				t.Errorf("%s: %s leaks", p, k)
			}
		}
		if v, _ := rl("HTTP_ADDR"); v != ":1" || rg("HTTP_ADDR") != ":1" {
			t.Errorf("%s: other variables must pass", p)
		}
	}
	if v, ok := RuntimeLookup(l, db.ProfileMigrate)("DB_MIGRATE_DSN"); !ok || v != "secret" || RuntimeGetenv(get, db.ProfileMigrate)("DB_MIGRATE_DSN") != "secret" {
		t.Error("the migrate profile must read its DSN")
	}
}

func TestPlanRefusesAStrayOwnerDSNEvenWithMigrateOnBootFalse(t *testing.T) {
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileWorker, db.ProfileScheduler} {
		for _, k := range ownerVars {
			kv := []string{"DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "MIGRATE_ON_BOOT", "false", k, "x"}
			if p != db.ProfileAPI {
				kv = append(kv, "DB_SYSTEM_DSN", bootest.DSN)
			}
			_, err := NewPlan(fake(kv...), p)
			if err == nil || !strings.Contains(err.Error(), "DB_MIGRATE_DSN is not permitted") {
				t.Errorf("%s %s: %v", p, k, err)
			}
		}
	}
}

func TestPlanOptionsLookupHidesTheOwnerDSN(t *testing.T) {
	p, err := NewPlan(fake("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres"), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	in := fake("DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres", "DB_MIGRATE_DSN", "x")
	if _, ok := RuntimeLookup(in.Lookup, db.ProfileAPI)("DB_MIGRATE_DSN"); ok || p.Options.Lookup == nil {
		t.Fatal("owner DSN visible")
	}
}
