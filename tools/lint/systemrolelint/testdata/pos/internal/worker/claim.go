package worker

import (
	"context"

	"example.test/db"
)

const readIssues = `SELECT id FROM issues WHERE id = $1`

const claimJob = `UPDATE jobs SET state = 'running' WHERE id = $1`

func Sweep(ctx context.Context, d db.DB) error {
	return d.WithTx(ctx, db.TxOptions{System: true}, func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, claimJob)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM members WHERE x = 1")
		return helper(ctx, tx)
	})
}

func helper(ctx context.Context, tx db.Tx) error {
	_, err := tx.Exec(ctx, readIssues)
	return err
}

type W struct{ d db.DB }

func (w *W) opts() db.TxOptions { return db.TxOptions{System: true} }

func (w *W) Tick(ctx context.Context) error {
	return w.d.WithTx(ctx, w.opts(), func(ctx context.Context, tx db.Tx) error {
		_, err := tx.Exec(ctx, `SELECT count(*) FROM public.issues`)
		return err
	})
}

func Switch(ctx context.Context, tx db.Tx) error {
	_, err := tx.Exec(ctx, "set local role draqen_app")
	return err
}

const msg = "the session runs under SET ROLE"
