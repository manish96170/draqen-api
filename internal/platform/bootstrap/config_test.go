package bootstrap

import (
	"errors"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

const dsn = "postgres://u:pw@h:5432/d"

func TestLoadListsEveryMissingVariable(t *testing.T) {
	_, err := LoadFrom(env("AWS_LAMBDA_FUNCTION_NAME", "f"), db.ProfileWorker)
	var ce *ConfigError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConfigError, got %v", err)
	}
	want := []string{"DB_APP_DSN (or DB_APP_DSN_SSM)", "DB_SYSTEM_DSN (or DB_SYSTEM_DSN_SSM)", "QUEUE_URL_PREFIX or QUEUE_URLS_JSON"}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q lacks %q", err, w)
		}
	}
	if len(ce.Missing) != len(want) {
		t.Errorf("missing = %v, want exactly %v", ce.Missing, want)
	}
}

func TestLoadReportsInvalidAndMissingTogether(t *testing.T) {
	_, err := LoadFrom(env("QUEUE_MODE", "kafka", "OBS_LEVEL", "loud", "MIGRATE_ON_BOOT", "maybe", "FEATURE_FLAGS_JSON", "[",
		"QUEUE_URLS_JSON", "x", "DB_POOL_MAX", "0"), db.ProfileAPI)
	var ce *ConfigError
	if !errors.As(err, &ce) {
		t.Fatalf("want *ConfigError, got %v", err)
	}
	if len(ce.Missing) != 1 || len(ce.Invalid) != 6 {
		t.Fatalf("missing %v invalid %v", ce.Missing, ce.Invalid)
	}
}

func TestLoadProfileMatrix(t *testing.T) {
	cases := []struct {
		name string
		p    Profile
		kv   []string
		bad  string
	}{
		{"api with system pool", db.ProfileAPI, []string{"DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn}, "DB_SYSTEM_DSN is not permitted for profile api"},
		{"api with migrate pool", db.ProfileAPI, []string{"DB_APP_DSN", dsn, "DB_MIGRATE_DSN_SSM", "/p"}, "DB_MIGRATE_DSN is not permitted"},
		{"worker with migrate", db.ProfileWorker, []string{"DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn, "DB_MIGRATE_DSN", dsn}, "DB_MIGRATE_DSN is not permitted"},
		{"migrate with app", db.ProfileMigrate, []string{"DB_MIGRATE_DSN", dsn, "DB_APP_DSN", dsn}, "DB_APP_DSN is not permitted"},
		{"both forms", db.ProfileAPI, []string{"DB_APP_DSN", dsn, "DB_APP_DSN_SSM", "/p"}, "set only one of DB_APP_DSN"},
		{"secret arn", db.ProfileAPI, []string{"DB_APP_DSN_SECRET_ARN", "arn:x"}, "DB_APP_DSN_SECRET_ARN is not supported"},
	}
	for _, c := range cases {
		_, err := LoadFrom(env(append(c.kv, "QUEUE_MODE", "postgres")...), c.p)
		if err == nil || !strings.Contains(err.Error(), c.bad) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.bad)
		}
	}
}

func TestLoadOK(t *testing.T) {
	s, err := LoadFrom(env("DB_APP_DSN_SSM", "/dq/app", "DB_AUTH_DSN", dsn, "STAGE", "prod", "OBS_LEVEL", "Full", "QUEUE_MODE", "sqs",
		"QUEUE_URLS_JSON", `{"events":"https://q/e"}`, "FEATURE_FLAGS_JSON", `{"x":true}`), db.ProfileAPI)
	if err != nil {
		t.Fatal(err)
	}
	if s.Refs["DB_APP_DSN"] != "/dq/app" || s.DB.AuthDSN != dsn || s.DB.AppDSN != "" || s.Stage != "prod" || s.ObsLevel != obs.Full ||
		s.Queue != QueueSQS || s.QueueURLs["events"] != "https://q/e" || s.MigrateOnBoot || s.FeatureFlags["x"] == nil || s.Release != "dev" {
		t.Fatalf("unexpected settings %+v", s)
	}
}

func TestLoadDefaultsByRuntimeShape(t *testing.T) {
	c, err := LoadFrom(env("DB_APP_DSN", dsn), db.ProfileAPI)
	if err != nil || c.DB.Mode != db.ModePG || c.Queue != QueuePostgres || !c.MigrateOnBoot {
		t.Fatalf("container: %+v %v", c, err)
	}
	l, err := LoadFrom(env("DB_APP_DSN", dsn, "AWS_LAMBDA_FUNCTION_NAME", "f", "QUEUE_URL_PREFIX", "https://q/"), db.ProfileAPI)
	if err != nil || l.DB.Mode != db.ModeNeon || l.Queue != QueueSQS {
		t.Fatalf("lambda: %+v %v", l, err)
	}
}

func TestConfigErrorNeverHoldsAValue(t *testing.T) {
	_, err := LoadFrom(env("DB_APP_DSN", dsn, "DB_SYSTEM_DSN", dsn), db.ProfileAPI)
	if err == nil || strings.Contains(err.Error(), "pw@") {
		t.Fatalf("err = %v", err)
	}
}

const sentinel = "S3NTINEL-pw-9f3a"

func TestNoInputValueEverReachesAnError(t *testing.T) {
	bad := []string{"DB_MODE", "DB_POOL_MAX", "DB_POOL_MIN", "DB_STMT_TIMEOUT", "QUEUE_MODE", "OBS_LEVEL", "MIGRATE_ON_BOOT",
		"FEATURE_FLAGS_JSON", "QUEUE_URLS_JSON", "DB_APP_DSN_SECRET_ARN"}
	var kv []string
	for _, k := range bad {
		kv = append(kv, k, sentinel)
	}
	kv = append(kv, "DB_SYSTEM_DSN", sentinel, "DB_APP_DSN", sentinel, "DB_APP_DSN_SSM", sentinel)
	_, err := LoadFrom(env(kv...), db.ProfileAPI)
	if err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("err = %v", err)
	}
	_, err = LoadFrom(env("DB_APP_DSN", sentinel, "DB_MODE", sentinel), "bad-"+sentinel)
	if err == nil || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("err = %v", err)
	}
}

func TestEveryInvalidDBSettingIsReportedTogether(t *testing.T) {
	_, err := LoadFrom(env("DB_APP_DSN", dsn, "QUEUE_MODE", "postgres", "DB_MODE", "x", "DB_POOL_MAX", "0", "DB_POOL_MIN", "-1",
		"DB_STMT_TIMEOUT", "soon"), db.ProfileAPI)
	var ce *ConfigError
	if !errors.As(err, &ce) || len(ce.Invalid) != 4 {
		t.Fatalf("err = %v", err)
	}
	for _, w := range []string{"DB_MODE", "DB_POOL_MAX", "DB_POOL_MIN", "DB_STMT_TIMEOUT"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error lacks %s", w)
		}
	}
}

func TestMigrateNeedsNoQueueConfiguration(t *testing.T) {
	s, err := LoadFrom(env("DB_MIGRATE_DSN", dsn, "AWS_LAMBDA_FUNCTION_NAME", "f", "QUEUE_MODE", "kafka"), db.ProfileMigrate)
	if err != nil || s.Queue != "" {
		t.Fatalf("migrate on Lambda defaults: %+v %v", s.Queue, err)
	}
}

func TestConflictingPoolBoundsAreReportedWithOtherErrors(t *testing.T) {
	_, err := LoadFrom(env("DB_APP_DSN", dsn, "QUEUE_MODE", "postgres", "DB_POOL_MIN", "40", "DB_POOL_MAX", "7", "OBS_LEVEL", sentinel), db.ProfileAPI)
	var ce *ConfigError
	if !errors.As(err, &ce) || len(ce.Invalid) != 2 || !strings.Contains(err.Error(), "DB_POOL_MIN must not exceed DB_POOL_MAX") ||
		strings.Contains(err.Error(), "40") || strings.Contains(err.Error(), sentinel) {
		t.Fatalf("err = %v", err)
	}
	if _, err := LoadFrom(env("DB_APP_DSN", dsn, "QUEUE_MODE", "postgres", "DB_POOL_MIN", "5", "DB_POOL_MAX", "5"), db.ProfileAPI); err != nil {
		t.Fatalf("equal bounds are fine: %v", err)
	}
}

func TestEmptyQueueURLsAreRejected(t *testing.T) {
	for _, j := range []string{`{"events":""}`, `{"":"https://q/e"}`, `{"events":"  "}`} {
		_, err := LoadFrom(env("DB_APP_DSN", dsn, "QUEUE_MODE", "sqs", "QUEUE_URLS_JSON", j), db.ProfileAPI)
		if err == nil || !strings.Contains(err.Error(), "empty queue name or URL") {
			t.Errorf("%s: err = %v", j, err)
		}
	}
}
