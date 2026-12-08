package bootstrap

import (
	"strconv"
	"strings"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func (s *Settings) parseDB(lookup Lookup, lambda bool, pools Pools, ce *ConfigError) {
	get := func(k string) string { v, _ := lookup(k); return strings.TrimSpace(v) }
	hidden := checkDBVars(get, ce)
	wrapped := func(k string) (string, bool) {
		switch {
		case k == "DB_PROFILE":
			return string(s.Profile), true
		case hidden[k]:
			return "", false
		case k == "DB_MODE" && get(k) == "" && !lambda:
			return string(db.ModePG), true
		}
		return lookup(k)
	}
	cfg, err := db.FromLookup(wrapped)
	if err != nil {
		ce.bad("DB settings are invalid") // the db error may quote an input value, so it is never copied
	}
	if err == nil && cfg.PoolMin > cfg.PoolMax {
		ce.bad("DB_POOL_MIN must not exceed DB_POOL_MAX")
	}
	s.DB = cfg
	for _, v := range dsnVars {
		direct, ref, arn := get(v.env), get(v.env+"_SSM"), get(v.env+"_SECRET_ARN")
		switch {
		case v.rule(pools) == no && (direct != "" || ref != "" || arn != ""):
			ce.bad("%s is not permitted for profile %s (deployments must not provide it; only the migrate profile reads it)", v.env, s.Profile)
		case arn != "":
			ce.bad("%s_SECRET_ARN is not supported yet, use %s_SSM", v.env, v.env)
		case direct != "" && ref != "":
			ce.bad("set only one of %s and %s_SSM", v.env, v.env)
		case v.rule(pools) == required && direct == "" && ref == "":
			ce.miss(v.env + " (or " + v.env + "_SSM)")
		}
		if ref != "" {
			s.Refs[v.env] = ref
		}
	}
}

// checkDBVars reports every invalid DB setting by variable name only and returns the ones to hide from db.FromLookup (which would stop at the first).
func checkDBVars(get func(string) string, ce *ConfigError) map[string]bool {
	hidden := map[string]bool{}
	if v := get("DB_MODE"); v != "" {
		if _, err := db.ParseMode(v); err != nil {
			ce.bad("DB_MODE must be neon, rds, rds-proxy or pg")
			hidden["DB_MODE"] = true
		}
	}
	for _, k := range []string{"DB_POOL_MAX", "DB_POOL_MIN"} {
		min := int64(0)
		if k == "DB_POOL_MAX" {
			min = 1
		}
		if v := get(k); v != "" {
			if n, err := strconv.ParseInt(v, 10, 32); err != nil || n < min {
				ce.bad("%s must be an integer >= %d", k, min)
				hidden[k] = true
			}
		}
	}
	if v := get("DB_STMT_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			ce.bad("DB_STMT_TIMEOUT must be a positive duration such as 10s")
			hidden["DB_STMT_TIMEOUT"] = true
		}
	}
	return hidden
}
