package db

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	secretPW = "s3cr3t-pw"
	dsnReq   = "postgres://app:" + secretPW + "@ep-a-pooler.invalid/draqen?sslmode=require"
	dsnFull  = "postgres://app:" + secretPW + "@db.invalid/draqen?sslmode=verify-full"
)

func testCfg(m Mode) Config {
	return Config{Mode: m, PoolMax: 4, PoolMin: 1, ConnMaxLife: 5 * time.Minute, ConnMaxIdle: 30 * time.Second, ConnectTimeout: 5 * time.Second}
}

func TestPoolConfigPerMode(t *testing.T) {
	cases := []struct {
		m    Mode
		dsn  string
		want pgx.QueryExecMode
	}{
		{ModeNeon, dsnReq, pgx.QueryExecModeCacheDescribe},
		{ModeRDS, dsnFull, pgx.QueryExecModeCacheStatement},
		{ModeRDSProxy, "postgres://a:b@x.proxy-abc.invalid/d?sslmode=require", pgx.QueryExecModeCacheDescribe},
		{ModePG, "postgres://a:b@localhost/d?sslmode=disable", pgx.QueryExecModeCacheStatement},
		{ModePG, "postgres://a:b@pgbouncer.invalid/d?sslmode=disable", pgx.QueryExecModeCacheDescribe},
	}
	for _, c := range cases {
		pc, err := buildPoolConfig(testCfg(c.m), c.dsn, RoleApp)
		if err != nil {
			t.Fatalf("%s: %v", c.m, err)
		}
		cc := pc.ConnConfig
		if cc.DefaultQueryExecMode != c.want || pc.MaxConns != 4 || pc.MinConns != 1 || pc.MaxConnLifetime != 5*time.Minute ||
			pc.MaxConnIdleTime != 30*time.Second || cc.ConnectTimeout != 5*time.Second {
			t.Errorf("%s: %v %d %d %v", c.m, cc.DefaultQueryExecMode, pc.MaxConns, pc.MinConns, cc.ConnectTimeout)
		}
		if _, ok := cc.RuntimeParams["statement_timeout"]; ok {
			t.Errorf("%s: statement_timeout must never be a startup parameter", c.m)
		}
	}
}

func TestSessionStateInDSNIsRefused(t *testing.T) {
	for _, p := range []string{"statement_timeout=5000", "lock_timeout=1", "search_path=public", "options=-c%20role%3Dx", "idle_in_transaction_session_timeout=1"} {
		for _, m := range []Mode{ModeNeon, ModeRDS, ModeRDSProxy, ModePG} {
			_, err := buildPoolConfig(testCfg(m), "postgres://a:"+secretPW+"@localhost/d?sslmode=disable&"+p, RoleApp)
			if err == nil && m != ModePG {
				t.Errorf("%s %s accepted", m, p)
			}
			if err == nil && m == ModePG {
				t.Errorf("%s %s accepted: one code path, no session state in any mode", m, p)
			}
			if err != nil && strings.Contains(err.Error(), secretPW) {
				t.Errorf("DSN leaked: %v", err)
			}
		}
	}
}

func TestTLSRulesPerMode(t *testing.T) {
	plain := "postgres://a:b@db.invalid/d?sslmode="
	cases := []struct {
		m    Mode
		mode string
		ok   bool
	}{
		{ModeNeon, "require", true}, {ModeNeon, "verify-full", true}, {ModeNeon, "disable", false}, {ModeNeon, "prefer", false}, {ModeNeon, "allow", false},
		{ModeRDS, "verify-full", true}, {ModeRDS, "require", false}, {ModeRDS, "verify-ca", false},
		{ModeRDSProxy, "require", true}, {ModeRDSProxy, "disable", false}, {ModePG, "disable", true},
	}
	for _, c := range cases {
		_, err := buildPoolConfig(testCfg(c.m), plain+c.mode, RoleApp)
		if (err == nil) != c.ok {
			t.Errorf("%s sslmode=%s: %v", c.m, c.mode, err)
		}
	}
}

func TestMigrateDSNMustBeDirect(t *testing.T) {
	for _, h := range []string{"ep-a-pooler.invalid", "x.proxy-abc.invalid", "pgbouncer.invalid"} {
		if _, err := buildPoolConfig(testCfg(ModePG), "postgres://a:b@"+h+"/d", RoleMigrate); err == nil {
			t.Errorf("%s accepted for migrate", h)
		}
	}
	pc, err := buildPoolConfig(testCfg(ModePG), "postgres://a:b@direct.invalid/d", RoleMigrate)
	if err != nil || pc.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeSimpleProtocol {
		t.Fatalf("%v", err)
	}
	if _, err := buildPoolConfig(testCfg(ModePG), "postgres://a:b@ep-a-pooler.invalid/d", RoleApp); err != nil {
		t.Fatalf("a pooled app DSN is fine: %v", err)
	}
}

func TestInvalidDSNErrorNeverEchoesTheDSN(t *testing.T) {
	_, err := buildPoolConfig(testCfg(ModeNeon), "postgres://app:"+secretPW+"@host.invalid:notaport/d", RoleApp)
	if err == nil || strings.Contains(err.Error(), secretPW) || strings.Contains(err.Error(), "host.invalid") {
		t.Fatalf("%v", err)
	}
}
