//go:build dbtest

package roles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// F27-I02: the migrate bootstrap action on a real PostgreSQL 16, run by a non-superuser CREATEROLE principal on a cluster with no draqen role.
type bootEnv struct {
	*env
	secret map[string]string // login role to its throwaway password (built at run time)
	refs   map[string]string
}

var loginRoles = []string{"draqen_app", "draqen_worker", "draqen_system", "draqen_authn", "draqen_public", "draqen_reporting", "draqen_rollup", "draqen_instance"}

func newBootEnv(t *testing.T) *bootEnv {
	t.Helper()
	b := &bootEnv{env: startContainer(t), secret: map[string]string{}, refs: map[string]string{}}
	su := b.conn(t, "postgres", "postgres")
	for _, q := range []string{
		fmt.Sprintf(`CREATE ROLE boot LOGIN CREATEROLE NOSUPERUSER PASSWORD '%s'`, b.pw),
		fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOCREATEROLE`, b.pw), `CREATE DATABASE draqen OWNER draqen_migrate`,
	} {
		if _, err := su.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range loginRoles {
		b.secret[r], b.refs[r] = "pw-"+r+"-"+randHex(10), "env:DRAQEN_PW_"+strings.ToUpper(r)
	}
	return b
}

func (b *bootEnv) params(dsnUser string) migrate.RolesParams {
	return migrate.RolesParams{DSN: b.dsn(dsnUser, "draqen"), ScriptPath: root + "/deploy/sql/draqen_roles.sql", Refs: b.refs, LockWait: 2 * time.Second,
		Resolve: func(_ context.Context, ref string) (string, error) {
			for r, v := range b.refs {
				if v == ref {
					return b.secret[r], nil
				}
			}
			return "", errors.New("unknown ref")
		}}
}

func (b *bootEnv) catalog(t *testing.T) string {
	t.Helper()
	rows, err := b.conn(t, "postgres", "draqen").Query(context.Background(), `SELECT format('%s login=%s inherit=%s super=%s createrole=%s createdb=%s repl=%s bypass=%s', rolname, rolcanlogin::text,
	  rolinherit::text, rolsuper::text, rolcreaterole::text, rolcreatedb::text, rolreplication::text, rolbypassrls::text) FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname <> 'draqen_migrate' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	m, _ := b.conn(t, "postgres", "draqen").Query(context.Background(), `SELECT g.rolname || '>' || u.rolname || ':' || m.set_option || m.inherit_option || m.admin_option
	  FROM pg_auth_members m JOIN pg_roles g ON g.oid = m.roleid JOIN pg_roles u ON u.oid = m.member WHERE g.rolname LIKE 'draqen\_%' OR u.rolname LIKE 'draqen\_%' ORDER BY 1`)
	defer m.Close()
	for m.Next() {
		var s string
		_ = m.Scan(&s)
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func (b *bootEnv) canLogin(role string) error {
	c, err := pgx.Connect(context.Background(), fmt.Sprintf("postgres://%s:%s@%s/draqen?sslmode=disable", role, b.secret[role], b.addr))
	if err == nil {
		err = c.Close(context.Background())
	}
	return err
}

func wantCode(t *testing.T, err error, code string) *migrate.RolesError {
	t.Helper()
	var re *migrate.RolesError
	if !errors.As(err, &re) || re.Code != code {
		t.Fatalf("want a %q RolesError, got %v", code, err)
	}
	return re
}

func TestRoleBootstrapTakesItsAdvisoryLock(t *testing.T) {
	b := newBootEnv(t)
	ctx := context.Background()
	holder, err := pgx.Connect(ctx, b.dsn("postgres", "draqen"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(hashtext('draqen-roles-bootstrap'))`); err != nil {
		t.Fatal(err)
	}
	p := b.params("boot")
	p.LockWait = 400 * time.Millisecond
	if err := migrate.Roles(ctx, p); !errors.Is(err, migrate.ErrLockTimeout) {
		t.Fatalf("held lock: %v", err)
	}
	var n int
	if err := holder.QueryRow(ctx, `SELECT count(*) FROM pg_roles WHERE rolname LIKE 'draqen\_%' AND rolname <> 'draqen_migrate'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a bootstrap without the lock created %d roles (%v)", n, err)
	}
}
