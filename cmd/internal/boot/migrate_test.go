package boot

import (
	"context"
	"errors"
	"os"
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

func osIn(t *testing.T, kv ...string) Inputs {
	t.Helper()
	for i := 0; i+1 < len(kv); i += 2 {
		t.Setenv(kv[i], kv[i+1])
	}
	return Inputs{Lookup: os.LookupEnv}
}

func TestMigrateOnBootIsOffByDefaultAndLeavesTheVariablesForThePlanToRefuse(t *testing.T) {
	for _, kv := range [][]string{{"DB_MIGRATE_DSN", "d"}, {"MIGRATE_ON_BOOT", "false", "DB_MIGRATE_DSN", "d"}} {
		r := &recorder{}
		if err := MigrateOnBoot(context.Background(), osIn(t, kv...), r.run); err != nil || len(r.got) != 0 {
			t.Fatalf("%v %v", err, r.got)
		}
		if os.Getenv("DB_MIGRATE_DSN") != "d" {
			t.Fatal("an off boot step must not touch the environment")
		}
	}
}

func TestMigrateOnBootRunsExpandOnlyThenDropsTheOwnerDSN(t *testing.T) {
	r := &recorder{}
	in := osIn(t, "MIGRATE_ON_BOOT", "true", "STAGE", "dev", "DB_MIGRATE_DSN", "dsn", "DB_MIGRATE_DSN_SSM", "", "APP_RELEASE", "1.2.3")
	if err := MigrateOnBoot(context.Background(), in, r.run); err != nil || len(r.got) != 1 || r.got[0].DSN != "dsn" || r.got[0].Release != "1.2.3" || r.got[0].Contract {
		t.Fatalf("%v %+v", err, r.got)
	}
	for _, k := range ownerVars {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s is still in the process environment", k)
		}
	}
	if os.Getenv("APP_RELEASE") != "1.2.3" {
		t.Error("other variables must stay")
	}
}

func TestMigrateOnBootFailsClosedAndStillDropsTheDSN(t *testing.T) {
	cases := map[string][]string{
		"bad value":  {"MIGRATE_ON_BOOT", "maybe", "DB_MIGRATE_DSN", "d"},
		"prod stage": {"MIGRATE_ON_BOOT", "true", "STAGE", "prod", "DB_MIGRATE_DSN", "d", "APP_RELEASE", "1.0.0"},
		"no dsn":     {"MIGRATE_ON_BOOT", "true", "APP_RELEASE", "1.0.0"},
		"both dsns":  {"MIGRATE_ON_BOOT", "true", "DB_MIGRATE_DSN", "d", "DB_MIGRATE_DSN_SSM", "/p"},
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			r := &recorder{}
			if err := MigrateOnBoot(context.Background(), osIn(t, kv...), r.run); err == nil || len(r.got) != 0 {
				t.Errorf("err=%v ran=%d", err, len(r.got))
			}
			if name != "bad value" && os.Getenv("DB_MIGRATE_DSN") != "" {
				t.Error("the owner DSN stayed in the environment")
			}
		})
	}
	t.Run("run failure", func(t *testing.T) {
		r := &recorder{err: &migrate.StepError{Module: "m", Version: 1, Name: "n", Code: "42601"}}
		err := MigrateOnBoot(context.Background(), osIn(t, "MIGRATE_ON_BOOT", "true", "DB_MIGRATE_DSN", "secret-dsn"), r.run)
		var se *SafeError
		if !errors.As(err, &se) || se.Class != "migrate" || strings.Contains(se.Msg, "secret-dsn") || !strings.Contains(se.Msg, "42601") {
			t.Fatalf("%v", err)
		}
		if os.Getenv("DB_MIGRATE_DSN") != "" {
			t.Fatal("a failed step must drop the DSN too")
		}
	})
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
