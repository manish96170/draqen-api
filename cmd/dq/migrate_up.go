//go:build ops

package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/devtool"
	"github.com/manish96170/draqen-api/internal/platform/migrate"
)

// runMigrate runs the F00 8.6 runner (`dq migrate up|down|status|repair|new|partitions`) with the DSN from DB_MIGRATE_DSN. A usage error of the runner
// is reported as a dq usage error (exit 2).
func runMigrate(ctx context.Context, getenv func(string) string, args []string) error {
	err := migrate.CLI{Getenv: getenv, Out: os.Stdout, Verify: verifyRoles}.Run(ctx, args)
	if errors.Is(err, migrate.ErrUsage) {
		return fmt.Errorf("%w: %v", devtool.ErrUsage, err)
	}
	return err
}

// verifyRoles is the check after the roles bootstrap: no runtime role bypasses RLS or is a superuser and draqen_app exists (db.AssertRoles). The
// catalogue audit of the role graph (db.AssertRoleGraph) runs at every process start, where it can call ops.role_report as a runtime role.
func verifyRoles(ctx context.Context, c *pgx.Conn) error { return db.AssertRoles(ctx, c) }
