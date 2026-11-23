package db

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestModeMatrix(t *testing.T) {
	type row struct {
		m          Mode
		p          Profile
		lambda     bool
		max, min   int32
		life, idle time.Duration
		connect    time.Duration
		wake       int
	}
	min5, s30, min30 := 5*time.Minute, 30*time.Second, 30*time.Minute
	rows := []row{
		{ModeNeon, ProfileAPI, true, 2, 0, min5, s30, 5 * time.Second, 3},
		{ModeNeon, ProfileWorker, true, 2, 0, min5, s30, 5 * time.Second, 3},
		{ModeNeon, ProfileAPI, false, 10, 0, min5, min5, 5 * time.Second, 3},
		{ModeNeon, ProfileWorker, false, 5, 0, min5, min5, 5 * time.Second, 3},
		{ModeRDS, ProfileAPI, true, 2, 0, min5, s30, 3 * time.Second, 1},
		{ModeRDS, ProfileAPI, false, 20, 2, min5, min5, 3 * time.Second, 1},
		{ModeRDS, ProfileWorker, false, 10, 2, min5, min5, 3 * time.Second, 1},
		{ModeRDSProxy, ProfileAPI, true, 2, 0, min5, s30, 3 * time.Second, 1},
		{ModeRDSProxy, ProfileAPI, false, 20, 2, min5, min5, 3 * time.Second, 1},
		{ModeRDSProxy, ProfileWorker, false, 20, 2, min5, min5, 3 * time.Second, 1},
		{ModePG, ProfileAPI, false, 10, 2, min30, min5, 3 * time.Second, 1},
		{ModePG, ProfileWorker, false, 10, 2, min30, min5, 3 * time.Second, 1},
		{ModePG, ProfileMigrate, false, 1, 2, min30, min5, 3 * time.Second, 0},
	}
	for _, r := range rows {
		got := defaultsFor(r.m, r.p, r.lambda)
		if r.p == ProfileMigrate {
			r.min = 0
			r.life, r.idle = got.ConnLife, got.ConnIdle
		}
		if got.PoolMax != r.max || got.PoolMin != r.min || got.ConnLife != r.life || got.ConnIdle != r.idle || got.Connect != r.connect || got.Wake != r.wake {
			t.Errorf("%s/%s/lambda=%v: %+v", r.m, r.p, r.lambda, got)
		}
		if got.Acquire != 3*time.Second {
			t.Errorf("acquire timeout is 3s: %v", got.Acquire)
		}
	}
}

func TestStatementTimeoutByProfile(t *testing.T) {
	for p, want := range map[Profile]time.Duration{ProfileAPI: 10 * time.Second, ProfileWorker: 14 * time.Minute, ProfileScheduler: 14 * time.Minute, ProfileTest: 10 * time.Second, ProfileMigrate: 0} {
		if got := defaultsFor(ModeNeon, p, true).Stmt; got != want {
			t.Errorf("%s: %v", p, got)
		}
	}
	l := limitsFor(ProfileAPI, 10*time.Second)
	if l.Lock != 3*time.Second || l.IdleTx != 15*time.Second || l.Wall != 25*time.Second {
		t.Fatalf("api: %+v", l)
	}
	w := limitsFor(ProfileWorker, 14*time.Minute)
	if w.Lock != 30*time.Second || w.Wall != 14*time.Minute {
		t.Fatalf("worker: %+v", w)
	}
	if limitsFor(ProfileAPI, time.Minute).Wall != time.Minute {
		t.Fatal("the wall clock never undercuts the statement timeout")
	}
}

func TestExecModeTable(t *testing.T) {
	cases := []struct {
		m      Mode
		pooled bool
		want   pgx.QueryExecMode
	}{
		{ModeNeon, true, pgx.QueryExecModeCacheDescribe}, {ModeNeon, false, pgx.QueryExecModeCacheDescribe},
		{ModeRDS, false, pgx.QueryExecModeCacheStatement}, {ModeRDSProxy, true, pgx.QueryExecModeCacheDescribe},
		{ModePG, false, pgx.QueryExecModeCacheStatement}, {ModePG, true, pgx.QueryExecModeCacheDescribe},
	}
	for _, c := range cases {
		if got := execModeFor(c.m, c.pooled); got != c.want {
			t.Errorf("%s pooled=%v: %v", c.m, c.pooled, got)
		}
	}
}

func TestParseModeIsClosedAndDefaultsToNeon(t *testing.T) {
	if m, err := ParseMode(""); err != nil || m != ModeNeon {
		t.Fatalf("%v %v", m, err)
	}
	for _, ok := range []string{"neon", "RDS", " rds-proxy ", "pg"} {
		if _, err := ParseMode(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"aurora", "postgres", "neon;", "rds_proxy"} {
		if _, err := ParseMode(bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
}

func TestParseProfileFailsClosedOnEmpty(t *testing.T) {
	if _, err := ParseProfile(""); err == nil {
		t.Fatal("zero-value profile must be refused (PR1-D2 proposal)")
	}
	for _, p := range profiles {
		if got, err := ParseProfile(string(p)); err != nil || got != p {
			t.Errorf("%s", p)
		}
	}
}
