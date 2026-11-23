package db

import (
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	ModeNeon     Mode = "neon"
	ModeRDS      Mode = "rds"
	ModeRDSProxy Mode = "rds-proxy"
	ModePG       Mode = "pg"
)

// ParseMode maps DB_MODE to a Mode; the empty string is the default "neon" (D-F00-3), an unknown value is an error (closed list).
func ParseMode(s string) (Mode, error) {
	switch m := Mode(strings.ToLower(strings.TrimSpace(s))); m {
	case "":
		return ModeNeon, nil
	case ModeNeon, ModeRDS, ModeRDSProxy, ModePG:
		return m, nil
	}
	return "", fmt.Errorf("db: unknown mode %q (neon|rds|rds-proxy|pg)", s)
}

var profiles = []Profile{ProfileAPI, ProfileWorker, ProfileScheduler, ProfileMigrate, ProfileTest}

// ParseProfile accepts the closed list of profiles; the empty string is rejected (fail closed, PR1-D2).
func ParseProfile(s string) (Profile, error) {
	for _, p := range profiles {
		if string(p) == strings.ToLower(strings.TrimSpace(s)) {
			return p, nil
		}
	}
	return "", fmt.Errorf("db: unknown or missing profile %q (api|worker|scheduler|migrate|test)", s)
}

// execModeFor is the pgx exec mode row of the F00 2.2 table; pg uses CacheDescribe only behind a pooler host.
func execModeFor(m Mode, pooledHost bool) pgx.QueryExecMode {
	switch m {
	case ModeNeon, ModeRDSProxy:
		return pgx.QueryExecModeCacheDescribe
	case ModeRDS:
		return pgx.QueryExecModeCacheStatement
	}
	if pooledHost {
		return pgx.QueryExecModeCacheDescribe
	}
	return pgx.QueryExecModeCacheStatement
}

// tuning holds the pool and timeout defaults of the F00 2.2 table for one mode, profile and runtime shape.
type tuning struct {
	PoolMax, PoolMin   int32
	ConnLife, ConnIdle time.Duration
	Connect, Acquire   time.Duration
	Stmt               time.Duration
	Wake               int
}

func defaultsFor(m Mode, p Profile, lambda bool) tuning {
	t := tuning{PoolMax: 2, ConnLife: 5 * time.Minute, ConnIdle: 30 * time.Second, Connect: 3 * time.Second, Acquire: 3 * time.Second, Stmt: 10 * time.Second, Wake: 1}
	worker := p == ProfileWorker || p == ProfileScheduler
	if m == ModeNeon {
		t.Connect, t.Wake = 5*time.Second, 3
	}
	if worker {
		t.Stmt = 14 * time.Minute
	}
	switch {
	case p == ProfileMigrate:
		t.PoolMax, t.Stmt, t.Wake = 1, 0, 0
	case p == ProfileTest:
		t.PoolMax = 4
	case !lambda:
		t.ConnIdle = 5 * time.Minute
		t.PoolMax = containerPoolMax(m, worker)
		if m != ModeNeon {
			t.PoolMin = 2
		}
		if m == ModePG {
			t.ConnLife = 30 * time.Minute
		}
	}
	return t
}

func containerPoolMax(m Mode, worker bool) int32 {
	switch {
	case m == ModeNeon && worker:
		return 5
	case m == ModeNeon, m == ModePG:
		return 10
	case m == ModeRDS && worker:
		return 10
	}
	return 20
}

// txLimits are the per-transaction values sent with set_config(..., true); never a startup parameter or session SET.
type txLimits struct{ Stmt, Lock, IdleTx, Wall time.Duration }

func limitsFor(p Profile, stmt time.Duration) txLimits {
	l := txLimits{Stmt: stmt, Lock: 3 * time.Second, IdleTx: 15 * time.Second, Wall: 25 * time.Second}
	if p == ProfileWorker || p == ProfileScheduler {
		l.Lock, l.Wall = 30*time.Second, 14*time.Minute
	}
	if stmt > l.Wall {
		l.Wall = stmt
	}
	return l
}
