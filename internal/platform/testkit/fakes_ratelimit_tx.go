package testkit

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

var _ ratelimit.TxStore = (*RLTxStore)(nil)

// RLTxStore is RLStore behind the transaction-only interface of the api profile: it needs no transaction in ctx and keeps no levels. For the
// real behaviour (workspace binding, receipts, rollback) use ratelimit.APIStore against a database.
type RLTxStore struct{ RLStore }

func (s *RLTxStore) MergeTx(ctx context.Context, ds []ratelimit.Delta) ([]ratelimit.Merged, error) {
	return s.Merge(ctx, ds)
}

func (s *RLTxStore) AddUsageTx(ctx context.Context, r []ratelimit.UsageRow) error {
	return s.AddUsage(ctx, r)
}
