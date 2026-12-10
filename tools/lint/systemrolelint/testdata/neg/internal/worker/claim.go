package worker

import (
	"context"

	"example.test/db"
)

const claimJob = `UPDATE jobs SET state = 'running' WHERE id = $1 FOR UPDATE SKIP LOCKED`

const readIssues = `SELECT id FROM issues WHERE id = $1`

// The system step touches only the job row; the tenant read runs as the app role.
func Run(ctx context.Context, d db.DB, ws string) error {
	if err := d.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, claimJob)
		return err
	}); err != nil {
		return err
	}
	return d.WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, readIssues)
		return err
	})
}

func shadow(ctx context.Context, tx db.Tx) error {
	readIssues := "SELECT 1"
	_, err := tx.Exec(ctx, readIssues)
	return err
}

// A system function with a local of the same name as a tenant-table const does not resolve to it.
func Sys(ctx context.Context, d db.DB) error {
	return d.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error { return shadow(ctx, tx) })
}
