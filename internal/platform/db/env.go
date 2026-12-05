package db

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// FromEnv reads DB_MODE (default neon), DB_PROFILE (required), the four DSN variables and the overrides DB_POOL_MAX, DB_POOL_MIN and
// DB_STMT_TIMEOUT (a Go duration). Every other field comes from the mode table of F00 2.2 for the runtime shape (Lambda when
// AWS_LAMBDA_FUNCTION_NAME is set). DSN presence is checked by Open per profile; errors never contain a DSN.
func FromEnv() (Config, error) { return fromEnv(os.LookupEnv) }

// FromLookup is FromEnv over any lookup function (bootstrap parses its own env source, tests pass a map).
func FromLookup(lookup func(string) (string, bool)) (Config, error) { return fromEnv(lookup) }

func fromEnv(lookup func(string) (string, bool)) (Config, error) {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	mode, err := ParseMode(get("DB_MODE"))
	if err != nil {
		return Config{}, err
	}
	profile, err := ParseProfile(get("DB_PROFILE"))
	if err != nil {
		return Config{}, fmt.Errorf("db: DB_PROFILE: %w", err)
	}
	_, lambda := lookup("AWS_LAMBDA_FUNCTION_NAME")
	t := defaultsFor(mode, profile, lambda)
	c := Config{Mode: mode, Profile: profile, AppDSN: get("DB_APP_DSN"), SystemDSN: get("DB_SYSTEM_DSN"), AuthDSN: get("DB_AUTH_DSN"),
		MigrateDSN: get("DB_MIGRATE_DSN"), PoolMax: t.PoolMax, PoolMin: t.PoolMin, ConnMaxLife: t.ConnLife, ConnMaxIdle: t.ConnIdle,
		StmtTimeout: t.Stmt, ConnectTimeout: t.Connect, WakeRetries: t.Wake, AcquireTimeout: t.Acquire}
	if v := get("DB_POOL_MAX"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("db: DB_POOL_MAX must be an integer >= 1")
		}
		c.PoolMax = int32(n)
	}
	if v := get("DB_POOL_MIN"); v != "" {
		n, err := strconv.ParseInt(v, 10, 32)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("db: DB_POOL_MIN must be an integer >= 0")
		}
		c.PoolMin = int32(n)
	}
	if v := get("DB_STMT_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return Config{}, fmt.Errorf("db: DB_STMT_TIMEOUT must be a positive duration such as 10s")
		}
		c.StmtTimeout = d
	}
	return c, nil
}
