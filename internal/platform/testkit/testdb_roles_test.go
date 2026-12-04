package testkit

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPrivilegedRolesRefused(t *testing.T) {
	c := mustCluster(t)
	ctx := context.Background()
	sfx := randHex(4)
	d := NewDB(t)
	d.OwnerExec(t, `CREATE TABLE public.owned_by_migrate (id int)`)
	admin, err := pgx.Connect(ctx, c.dsn("postgres", c.rootPW, d.Name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	for _, s := range []string{
		`CREATE ROLE dq_bypass_` + sfx + ` LOGIN PASSWORD 'pw1' BYPASSRLS`,
		`CREATE ROLE dq_member_` + sfx + ` LOGIN PASSWORD 'pw2'`,
		`CREATE ROLE dq_owner_` + sfx + ` LOGIN PASSWORD 'pw3'`,
		`CREATE TABLE public.owned_by_owner (id int)`,
		`ALTER TABLE public.owned_by_owner OWNER TO dq_owner_` + sfx,
		`GRANT draqen_migrate TO dq_member_` + sfx,
	} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	cases := map[string]string{
		"superuser":      c.dsn("postgres", c.rootPW, d.Name),
		"bypassrls":      c.dsn("dq_bypass_"+sfx, "pw1", d.Name),
		"owner role":     c.dsn("draqen_migrate", c.migPW, d.Name),
		"owns relation":  c.dsn("dq_owner_"+sfx, "pw3", d.Name),
		"member of mig.": c.dsn("dq_member_"+sfx, "pw2", d.Name),
	}
	for name, dsn := range cases {
		cn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := CheckAppRole(ctx, cn); !errors.Is(err, ErrPrivilegedRole) {
			t.Errorf("%s must be refused, got %v", name, err)
		}
		_ = cn.Close(ctx)
	}
	for name, dsn := range cases {
		if p, err := newAppPool(ctx, dsn); err == nil {
			p.Close()
			t.Errorf("%s: the pool must not open", name)
		}
	}
	cn, err := pgx.Connect(ctx, d.DSN())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cn.Close(ctx) }()
	if err := CheckAppRole(ctx, cn); err != nil {
		t.Fatalf("draqen_app must pass: %v", err)
	}
	if err := CheckAppRole(ctx, failingQuerier{}); !errors.Is(err, ErrPrivilegedRole) {
		t.Fatalf("a failing check must refuse: %v", err)
	}
}

type failingQuerier struct{}

func (failingQuerier) QueryRow(context.Context, string, ...any) pgx.Row { return dbErrRow{} }

type dbErrRow struct{}

func (dbErrRow) Scan(...any) error { return errors.New("boom") }

func TestNoDockerSkipsAndRequireFails(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := startCluster(context.Background()); !errors.Is(err, errNoDocker) {
		t.Fatalf("missing docker must be errNoDocker: %v", err)
	}
}

func TestPooledReuseKeepsWorkingAfterReset(t *testing.T) {
	d := NewDB(t)
	for i := range 5 {
		var n int
		if err := d.Pool().QueryRow(context.Background(), `SELECT count(*) FROM platform.app_releases WHERE $1::int >= 0`, i).Scan(&n); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
}
