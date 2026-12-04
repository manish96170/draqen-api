//go:build dbtest

package eventqueue_test

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

func buildTemplate() error {
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, cl.dsn("postgres", cl.pw, "postgres"))
	if err != nil {
		return err
	}
	defer admin.Close(ctx)
	script, err := os.ReadFile("../../../../deploy/sql/draqen_roles.sql")
	if err != nil {
		return err
	}
	for _, step := range []string{
		fmt.Sprintf(`CREATE ROLE draqen_migrate LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE`, cl.pw),
		`CREATE DATABASE tpl OWNER draqen_migrate`,
		string(script),
		`ALTER ROLE draqen_app PASSWORD 'apppw'`,
		`ALTER ROLE draqen_system PASSWORD 'syspw'`,
	} {
		if _, err = admin.Exec(ctx, step, pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("roles bootstrap: %w", err)
		}
	}
	t, err := pgx.Connect(ctx, cl.dsn("draqen_migrate", cl.pw, "tpl"))
	if err != nil {
		return err
	}
	defer t.Close(ctx)
	_, files, err := migrate.Load(os.DirFS("../../../../db/migrations"))
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Module != "platform" {
			continue
		}
		// one transaction per file like the runner: SET LOCAL ROLE (the authz-epoch migration) only holds inside a transaction
		tx, err := t.Begin(ctx)
		if err != nil {
			return err
		}
		for _, stmt := range f.Up {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				_ = tx.Rollback(ctx)
				return fmt.Errorf("%s: %w", f.Name, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return nil
}
