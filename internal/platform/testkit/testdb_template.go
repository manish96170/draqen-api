package testkit

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
	"github.com/manish96170/draqen-api/internal/platform/partitions"
)

// templateGrantsSQL is TEST-ONLY: grants for fixture tables only (sql/template_grants.sql); the migration owns the real grants.
//
//go:embed sql/create_clone.sql
var createCloneSQL string

//go:embed sql/drop_clone.sql
var dropCloneSQL string

//go:embed sql/template_grants.sql
var templateGrantsSQL string

// migrationsRoot is db/migrations of this checkout, found by walking up from the working directory (go test runs in the package
// directory) and then from the test binary; DRAQEN_TEST_MIGRATIONS overrides it. It does not depend on compiler source paths (-trimpath).
func migrationsRoot() (string, error) {
	if d := os.Getenv("DRAQEN_TEST_MIGRATIONS"); d != "" {
		return d, nil
	}
	starts := []string{}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, dir := range starts {
		for ; ; dir = filepath.Dir(dir) {
			cand := filepath.Join(dir, "db", "migrations")
			if _, err := os.Stat(filepath.Join(cand, migrate.ModulesFile)); err == nil {
				return cand, nil
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return "", errors.New("testkit: db/migrations/modules.yaml not found (set DRAQEN_TEST_MIGRATIONS)")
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
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	r, err := migrate.New(migrate.NewPgStore(conn, nil), os.DirFS(root), migrate.Options{Release: "0.0.1"})
	if err != nil {
		return err
	}
	if _, err := r.Up(ctx); err != nil {
		return fmt.Errorf("testkit: template migrations failed: %w", err)
	}
	// The files alone give the daily tables partitions only up to the end of the bootstrap window (2026-12-23). Production runs the creator after the files
	// (migrate.Up), so the template does too, on the owner connection, for the tables that already have bounded partitions (F00-B97). Tables that start with only their
	// DEFAULT partition are left alone: their owners' suites do not expect partitions there.
	if _, err := (&partitions.Creator{Clock: clock.System(), DB: conn, BoundedOnly: true}).Run(ctx); err != nil {
		return fmt.Errorf("testkit: template partitions failed: %w", err)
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
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	_, err = conn.Exec(ctx, sql, pgx.QueryExecModeSimpleProtocol)
	return err
}

// readRolesScript is deploy/sql/draqen_roles.sql, found next to db/migrations of this checkout.
func readRolesScript() (string, error) {
	root, err := migrationsRoot()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, "..", "..", "deploy", "sql", "draqen_roles.sql")))
	if err != nil {
		return "", errors.New("testkit: deploy/sql/draqen_roles.sql not found")
	}
	return string(b), nil
}
