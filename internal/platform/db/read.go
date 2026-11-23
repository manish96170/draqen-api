package db

import "context"

// Read is WithTx{ReadOnly: true, Retry: 0} on the app pool with the same set_context step; the callback gets a Querier that cannot
// commit, roll back or reach the raw transaction. A write fails with SQLSTATE 25006 from the read-only transaction.
func (d *impl) Read(ctx context.Context, fn func(context.Context, Querier) error) error {
	return d.WithTx(ctx, TxOptions{ReadOnly: true}, func(c context.Context, tx Tx) error { return fn(c, querierOnly{tx}) })
}
