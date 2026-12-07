package boot

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/cmd/internal/bootest"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

type recorder struct {
	got []migrate.UpParams
	err error
}

func (r *recorder) run(_ context.Context, p migrate.UpParams) ([]migrate.Record, error) {
	r.got = append(r.got, p)
	return []migrate.Record{{}}, r.err
}

func in(kv ...string) Inputs { return Inputs{Lookup: bootest.Env(kv...)} }

func TestMigrateOnBootIsOffByDefaultAndHidesTheDSN(t *testing.T) {
	for _, kv := range [][]string{{"DB_MIGRATE_DSN", "d"}, {"MIGRATE_ON_BOOT", "false", "DB_MIGRATE_DSN", "d"}} {
		r := &recorder{}
		lk, err := MigrateOnBoot(context.Background(), in(kv...), r.run)
		if err != nil || len(r.got) != 0 {
			t.Fatalf("%v %v", err, r.got)
		}
		if _, ok := lk("DB_MIGRATE_DSN"); ok {
			t.Fatal("the plan must not see the migration DSN")
		}
	}
}

func TestMigrateOnBootRunsExpandOnlyWithTheEnvironment(t *testing.T) {
	r := &recorder{}
	lk, err := MigrateOnBoot(context.Background(), in("MIGRATE_ON_BOOT", "true", "STAGE", "dev", "DB_MIGRATE_DSN", "dsn", "APP_RELEASE", "1.2.3", "DB_APP_DSN", "a"), r.run)
	if err != nil || len(r.got) != 1 || r.got[0].DSN != "dsn" || r.got[0].Release != "1.2.3" || r.got[0].Contract {
		t.Fatalf("%v %+v", err, r.got)
	}
	if v, _ := lk("DB_APP_DSN"); v != "a" {
		t.Fatal("other settings must pass through")
	}
	if _, ok := lk("DB_MIGRATE_DSN_SSM"); ok {
		t.Fatal("the SSM reference must be hidden too")
	}
}

func TestMigrateOnBootFailsClosed(t *testing.T) {
	cases := map[string][]string{
		"bad value":  {"MIGRATE_ON_BOOT", "maybe", "DB_MIGRATE_DSN", "d"},
		"prod stage": {"MIGRATE_ON_BOOT", "true", "STAGE", "prod", "DB_MIGRATE_DSN", "d", "APP_RELEASE", "1.0.0"},
		"no dsn":     {"MIGRATE_ON_BOOT", "true", "APP_RELEASE", "1.0.0"},
		"both dsns":  {"MIGRATE_ON_BOOT", "true", "DB_MIGRATE_DSN", "d", "DB_MIGRATE_DSN_SSM", "/p"},
	}
	for name, kv := range cases {
		r := &recorder{}
		if lk, err := MigrateOnBoot(context.Background(), in(kv...), r.run); err == nil || lk != nil || len(r.got) != 0 {
			t.Errorf("%s: err=%v ran=%d", name, err, len(r.got))
		}
	}
	r := &recorder{err: &migrate.StepError{Module: "m", Version: 1, Name: "n", Code: "42601"}}
	_, err := MigrateOnBoot(context.Background(), in("MIGRATE_ON_BOOT", "true", "DB_MIGRATE_DSN", "secret-dsn"), r.run)
	var se *SafeError
	if !errors.As(err, &se) || se.Class != "migrate" || strings.Contains(se.Msg, "secret-dsn") || !strings.Contains(se.Msg, "42601") {
		t.Fatalf("%v", err)
	}
}

func TestMigrateDSNFromSSMReadsOnce(t *testing.T) {
	ssm := &bootest.CountingSSM{Vals: map[string]string{"/dq/migrate": "from-ssm"}}
	got, err := MigrateDSN(context.Background(), bootest.Env("DB_MIGRATE_DSN_SSM", "/dq/migrate"), ssm)
	if err != nil || got != "from-ssm" || ssm.Calls != 1 {
		t.Fatalf("%q %v %d", got, err, ssm.Calls)
	}
	if _, err := MigrateDSN(context.Background(), bootest.Env("DB_MIGRATE_DSN_SSM", "/missing"), ssm); err == nil {
		t.Fatal("a missing parameter must fail")
	}
}
