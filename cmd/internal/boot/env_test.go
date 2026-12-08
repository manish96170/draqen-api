package boot

import (
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var ownerVars = []string{"DB_MIGRATE_DSN", "DB_MIGRATE_DSN_SSM", "DB_MIGRATE_DSN_SECRET_ARN"}

func TestRuntimeViewsNeverReturnTheOwnerDSNExceptForMigrate(t *testing.T) {
	kv := []string{"HTTP_ADDR", ":1"}
	for _, k := range bootest.DeniedKeys() {
		kv = append(kv, k, "secret")
	}
	l := bootest.Env(kv...)
	get := func(k string) string { v, _ := l(k); return v }
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileWorker, db.ProfileScheduler, db.ProfileTest} {
		rl, rg := RuntimeLookup(l, p), RuntimeGetenv(get, p)
		for _, k := range bootest.DeniedKeys() {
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

func TestPlanOptionsLookupIsTheFilteredOne(t *testing.T) {
	for _, p := range []db.Profile{db.ProfileAPI, db.ProfileWorker, db.ProfileScheduler} {
		kv := []string{"DB_APP_DSN", bootest.DSN, "QUEUE_MODE", "postgres"}
		if p != db.ProfileAPI {
			kv = append(kv, "DB_SYSTEM_DSN", bootest.DSN)
		}
		base, leak := bootest.Env(kv...), false
		bootest.AssertPlanLookupDenies(t, func(l func(string) (string, bool)) func(string) (string, bool) {
			in := fake(kv...)
			in.Lookup = l
			plan, err := NewPlan(in, p)
			if err != nil {
				t.Fatal(err)
			}
			return plan.Options.Lookup
		}, &leak, base)
	}
}

func TestPlanRefusesAnyPGVariableInTheProcessEnvironment(t *testing.T) {
	for _, name := range append(bootest.DeniedKeys()[3:], "PGANYTHING") {
		for _, p := range []db.Profile{db.ProfileAPI, db.ProfileWorker, db.ProfileScheduler} {
			in := fake("DB_APP_DSN", bootest.DSN, "DB_SYSTEM_DSN", bootest.DSN, "QUEUE_MODE", "postgres")
			in.Environ = func() []string { return []string{"PATH=/bin", name + "=secret-value"} }
			_, err := NewPlan(in, p)
			var se *SafeError
			if err == nil || !errors.As(err, &se) || !strings.Contains(se.Msg, name) || strings.Contains(se.Msg, "secret-value") {
				t.Errorf("%s %s: %v", p, name, err)
			}
		}
	}
	in := fake("DB_MIGRATE_DSN", bootest.DSN)
	in.Environ = func() []string { return []string{"PGUSER=owner"} }
	if _, err := NewPlan(in, db.ProfileMigrate); err != nil {
		t.Fatalf("the migrate profile is not subject to the runtime rule: %v", err)
	}
}
