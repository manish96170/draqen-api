package db

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

type sessQ struct {
	Querier
	vals []any
}

func (q sessQ) QueryRow(context.Context, string, ...any) pgx.Row { return row{vals: q.vals} }

func TestCheckSessionIdentityAndPrivileges(t *testing.T) {
	cases := []struct {
		name string
		role Role
		v    []any
		ok   bool
	}{
		{"app ok", RoleApp, []any{"draqen_app", "draqen_app", false, false, false, false}, true},
		{"worker ok", RoleApp, []any{"draqen_worker", "draqen_worker", false, false, false, false}, true},
		{"system ok", RoleSystem, []any{"draqen_system", "draqen_system", false, false, false, false}, true},
		{"app pool as system", RoleApp, []any{"draqen_system", "draqen_system", false, false, false, false}, false},
		{"system pool as app", RoleSystem, []any{"draqen_app", "draqen_app", false, false, false, false}, false},
		{"superuser", RoleApp, []any{"draqen_app", "draqen_app", true, false, false, false}, false},
		{"bypassrls", RoleApp, []any{"draqen_app", "draqen_app", false, true, false, false}, false},
		{"can become bypass", RoleApp, []any{"draqen_app", "draqen_app", false, false, true, false}, false},
		{"owns tables", RoleApp, []any{"draqen_app", "draqen_app", false, false, false, true}, false},
		{"session user differs", RoleApp, []any{"draqen_app", "postgres", false, false, false, false}, false},
	}
	for _, c := range cases {
		err := checkSession(context.Background(), sessQ{vals: c.v}, c.role)
		if c.ok != (err == nil) || !c.ok && !errors.Is(err, ErrRoleViolation) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestEveryRuntimePoolInstallsTheSessionCheck(t *testing.T) {
	for _, r := range []Role{RoleApp, RoleSystem, RoleAuth} {
		pc, err := buildPoolConfig(Config{Mode: ModePG, PoolMax: 1}, "postgres://u:pw@localhost/db?sslmode=disable", r)
		if err != nil || pc.AfterConnect == nil {
			t.Errorf("%s: %v", r, err)
		}
	}
	pc, _ := buildPoolConfig(Config{Mode: ModePG, PoolMax: 1}, "postgres://u@localhost/db?sslmode=disable", RoleMigrate)
	if pc.AfterConnect != nil {
		t.Error("migrate pool is the owner login and is not a request pool")
	}
}
