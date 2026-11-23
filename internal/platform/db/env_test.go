package db

import (
	"strings"
	"testing"
	"time"
)

func envOf(kv map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := kv[k]; return v, ok }
}

func TestFromEnvDefaultsToNeonAndLambdaShape(t *testing.T) {
	c, err := fromEnv(envOf(map[string]string{"DB_PROFILE": "api", "DB_APP_DSN": "x", "AWS_LAMBDA_FUNCTION_NAME": "f"}))
	if err != nil || c.Mode != ModeNeon || c.PoolMax != 2 || c.PoolMin != 0 || c.StmtTimeout != 10*time.Second || c.WakeRetries != 3 || c.AppDSN != "x" {
		t.Fatalf("%+v %v", c, err)
	}
	c, _ = fromEnv(envOf(map[string]string{"DB_PROFILE": "worker", "DB_MODE": "rds"}))
	if c.PoolMax != 10 || c.PoolMin != 2 || c.StmtTimeout != 14*time.Minute {
		t.Fatalf("container worker on rds: %+v", c)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	c, err := fromEnv(envOf(map[string]string{"DB_PROFILE": "api", "DB_MODE": "pg", "DB_POOL_MAX": "7", "DB_POOL_MIN": "1", "DB_STMT_TIMEOUT": "3s"}))
	if err != nil || c.PoolMax != 7 || c.PoolMin != 1 || c.StmtTimeout != 3*time.Second || c.Mode != ModePG {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestFromEnvRejectsBadValuesWithoutEchoingDSNs(t *testing.T) {
	const secret = "postgres://u:hunter2@h.example/db"
	for name, kv := range map[string]map[string]string{
		"mode":    {"DB_PROFILE": "api", "DB_MODE": "mysql"},
		"profile": {"DB_APP_DSN": secret},
		"badprof": {"DB_PROFILE": "root", "DB_APP_DSN": secret},
		"max":     {"DB_PROFILE": "api", "DB_POOL_MAX": "0", "DB_APP_DSN": secret},
		"min":     {"DB_PROFILE": "api", "DB_POOL_MIN": "-1", "DB_APP_DSN": secret},
		"stmt":    {"DB_PROFILE": "api", "DB_STMT_TIMEOUT": "-1s", "DB_APP_DSN": secret},
		"stmtnan": {"DB_PROFILE": "api", "DB_STMT_TIMEOUT": "fast", "DB_APP_DSN": secret},
	} {
		_, err := fromEnv(envOf(kv))
		if err == nil || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "h.example") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFromEnvReadsProcessEnvironment(t *testing.T) {
	t.Setenv("DB_PROFILE", "scheduler")
	t.Setenv("DB_MODE", "")
	t.Setenv("DB_APP_DSN", "a")
	t.Setenv("DB_SYSTEM_DSN", "s")
	t.Setenv("DB_AUTH_DSN", "u")
	t.Setenv("DB_MIGRATE_DSN", "m")
	c, err := FromEnv()
	if err != nil || c.Profile != ProfileScheduler || c.AppDSN != "a" || c.SystemDSN != "s" || c.AuthDSN != "u" || c.MigrateDSN != "m" {
		t.Fatalf("%+v %v", c, err)
	}
}
