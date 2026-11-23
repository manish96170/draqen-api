package testkit

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// templateGrantsSQL is TEST-ONLY and UNAPPROVED (see sql/template_grants.sql).
//
//go:embed sql/create_clone.sql
var createCloneSQL string

//go:embed sql/drop_clone.sql
var dropCloneSQL string

//go:embed sql/template_grants.sql
var templateGrantsSQL string

// migrationsRoot is db/migrations of this checkout, found from this source file; DRAQEN_TEST_MIGRATIONS overrides it.
func migrationsRoot() (string, error) {
	if d := os.Getenv("DRAQEN_TEST_MIGRATIONS"); d != "" {
		return d, nil
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", errors.New("testkit: cannot locate db/migrations")
	}
	dir := filepath.Join(filepath.Dir(file), "..", "..", "..", "db", "migrations")
	if _, err := os.Stat(filepath.Join(dir, migrate.ModulesFile)); err != nil {
		return "", errors.New("testkit: db/migrations/modules.yaml not found")
	}
	return dir, nil
}

// buildTemplate applies every real migration with the U06 runner, as draqen_migrate, to the template database (once per process),
// then grants the app role its table rights. Nothing connects to the template afterwards except CREATE DATABASE ... TEMPLATE.
func buildTemplate(ctx context.Context, c *cluster) error {
	root, err := migrationsRoot()
	if err != nil {
		return err
	}
	conn, err := migrate.Dial(ctx, c.migrateDSN(templateDB), 2*time.Minute, 30*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close(context.WithoutCancel(ctx))
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS(root), migrate.Options{Release: "0.0.1"})
	if err != nil {
		return err
	}
	if _, err := r.Up(ctx); err != nil {
		return fmt.Errorf("testkit: template migrations failed: %w", err)
	}
	if _, err := conn.Exec(ctx, templateGrantsSQL); err != nil {
		return errors.New("testkit: template grants failed")
	}
	return nil
}

// clone creates a database from the template; the template has no sessions, so the copy is a file-level copy.
func (c *cluster) clone(ctx context.Context, name string) error {
	c.cloneMu.Lock()
	defer c.cloneMu.Unlock()
	return c.adminExec(ctx, strings.ReplaceAll(createCloneSQL, "{{db}}", pgx.Identifier{name}.Sanitize()))
}

func (c *cluster) drop(ctx context.Context, name string) error {
	return c.adminExec(ctx, strings.ReplaceAll(dropCloneSQL, "{{db}}", pgx.Identifier{name}.Sanitize()))
}

// adminExec runs one statement as draqen_migrate (CREATEDB, owner of every clone) on the maintenance database.
func (c *cluster) adminExec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, c.migrateDSN("postgres"))
	if err != nil {
		return errors.New("testkit: admin connection failed")
	}
	defer conn.Close(context.WithoutCancel(ctx))
	_, err = conn.Exec(ctx, sql, pgx.QueryExecModeSimpleProtocol)
	return err
}
