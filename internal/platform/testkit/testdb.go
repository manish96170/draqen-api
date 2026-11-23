package testkit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestDB is one isolated database cloned from the migrated template. Its pool connects only as draqen_app; every new connection is verified
// (NOSUPERUSER, NOBYPASSRLS, owns nothing, member of no privileged role) and every release resets role and GUCs.
// NewDB, NewDBWith, Options, TestDB, Main, StopCluster, CheckAppRole and CheckTenantRLS are unapproved exports (spec names `testdb.New(t)`
// in package testkit/testdb.go; a subpackage `testdb` would not match the unit's file list). Owner question in the PR.
type TestDB struct {
	Name string
	pool *pgxpool.Pool
	c    *cluster
}

// Options: OwnerSQL runs as the schema owner (draqen_migrate) in the clone before the checks, for fixture tables; the checks still apply.
type Options struct{ OwnerSQL string }

// Main runs the package tests and removes the container afterwards. Use it as `func TestMain(m *testing.M) { testkit.Main(m) }`.
func Main(m *testing.M) {
	code := m.Run()
	StopCluster()
	os.Exit(code)
}

// NewDB clones the template as draqen_app. It skips the test when docker is unavailable (fails when DRAQEN_TEST_REQUIRE_DOCKER=1) and fails
// when any tenant table lacks FORCE ROW LEVEL SECURITY.
func NewDB(t testing.TB) *TestDB { t.Helper(); return NewDBWith(t, Options{}) }

func NewDBWith(t testing.TB, o Options) *TestDB {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	c, err := getCluster(ctx)
	switch {
	case errors.Is(err, errNoDocker) && os.Getenv("DRAQEN_TEST_REQUIRE_DOCKER") != "1":
		t.Skip("docker not available")
	case err != nil:
		t.Fatalf("testdb: %v", err)
	}
	d, err := open(ctx, c, o)
	if d != nil {
		t.Cleanup(d.close)
	}
	if err != nil {
		t.Fatalf("testdb: %v", err)
	}
	return d
}

func open(ctx context.Context, c *cluster, o Options) (*TestDB, error) {
	d := &TestDB{Name: "dq_" + randHex(6), c: c}
	if err := c.clone(ctx, d.Name); err != nil {
		return nil, errors.New("clone failed")
	}
	if o.OwnerSQL != "" {
		if err := d.ownerExec(ctx, o.OwnerSQL); err != nil {
			return d, fmt.Errorf("owner SQL failed: %w", err)
		}
	}
	var err error
	if d.pool, err = newAppPool(ctx, c.appDSN(d.Name)); err != nil {
		return d, err
	}
	if err := d.CheckTenantRLS(ctx); err != nil {
		return d, err
	}
	return d, d.pool.Ping(ctx)
}

// newAppPool refuses to hand out any connection that is not the plain draqen_app role (checked on every new connection).
func newAppPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("app DSN invalid")
	}
	cfg.MaxConns = 8
	cfg.AfterConnect = func(ctx context.Context, cn *pgx.Conn) error { return CheckAppRole(ctx, cn) }
	cfg.AfterRelease = resetSession
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("pool failed")
	}
	if err := p.Ping(ctx); err != nil {
		p.Close()
		return nil, ErrPrivilegedRole
	}
	return p, nil
}

// resetSession drops role, GUCs, temp state and prepared statements; a connection that cannot be reset is destroyed.
func resetSession(cn *pgx.Conn) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if cn.PgConn().TxStatus() != 'I' {
		return false
	}
	if _, err := cn.Exec(ctx, "DISCARD ALL"); err != nil {
		return false
	}
	return cn.DeallocateAll(ctx) == nil // pgx still caches the statements that DISCARD ALL dropped
}

func (d *TestDB) close() {
	if d.pool != nil {
		d.pool.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_ = d.c.drop(ctx, d.Name)
}

// Pool is the draqen_app pool; it is closed and the database dropped at test end.
func (d *TestDB) Pool() *pgxpool.Pool { return d.pool }

// DSN is the draqen_app connection string of this clone (a throwaway password; only valid inside this process's container).
func (d *TestDB) DSN() string { return d.c.appDSN(d.Name) }

// OwnerExec runs fixture DDL or seed SQL as the schema owner draqen_migrate (never the app role). Call CheckTenantRLS afterwards.
func (d *TestDB) OwnerExec(t testing.TB, sql string) {
	t.Helper()
	if err := d.ownerExec(context.Background(), sql); err != nil {
		t.Fatalf("testdb: owner SQL failed: %v", err)
	}
}

func (d *TestDB) ownerExec(ctx context.Context, sql string) error {
	cn, err := pgx.Connect(ctx, d.c.migrateDSN(d.Name))
	if err != nil {
		return errors.New("owner connection failed")
	}
	defer cn.Close(context.WithoutCancel(ctx))
	_, err = cn.Exec(ctx, sql, pgx.QueryExecModeSimpleProtocol)
	return err
}
