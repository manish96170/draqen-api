package ratelimit

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// AddUsage writes api_usage_hourly inside the request transaction of ctx and nowhere else: the rows commit or roll back with the request, the
// receipt (idempotency_keys, scope ratelimit.usage) is written in the same transaction, and the tenant policy of the table applies, so every row
// must belong to the workspace of that transaction (ErrInvalid otherwise, nothing written). No transaction, a read-only one or a system one
// (no workspace) fails with ErrOutsideTx. Rows are validated and merged like PgStore.AddUsage does; batch ids need not be UUIDv7 because a
// receipt written in the request transaction has no age bound to compare with.
func (s *APIStore) AddUsage(ctx context.Context, rows []UsageRow) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, r := range rows {
		if err := r.valid(); err != nil {
			return err
		}
	}
	if len(rows) == 0 {
		return nil
	}
	ti, ok := db.TxInfoFrom(ctx)
	if !ok || ti.Q == nil || !ti.Writes || ti.Workspace == uuid.Nil {
		return ErrOutsideTx
	}
	groups := map[string]map[pgUsageKey]UsageRow{}
	for _, r := range rows {
		if r.Workspace != ti.Workspace {
			return invalid("usage row of workspace %s in the transaction of workspace %s", r.Workspace, ti.Workspace)
		}
		if groups[r.Batch] == nil {
			groups[r.Batch] = map[pgUsageKey]UsageRow{}
		}
		k := pgUsageKey{r.Hour.UTC().Truncate(time.Hour), r.CredKind, r.CredID, r.Endpoint}
		groups[r.Batch][k] = mergeUsage(groups[r.Batch][k], r)
	}
	batches := make([]string, 0, len(groups))
	for b := range groups {
		batches = append(batches, b)
	}
	sort.Strings(batches)
	for _, b := range batches {
		if err := s.write(ctx, ti.Q, ti.Workspace, b, groups[b]); err != nil {
			return fmt.Errorf("ratelimit: usage write: %w", err)
		}
	}
	return nil
}
