package ratelimit

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// AddUsage writes api_usage_hourly as draqen_app in one transaction per (workspace, batch), the table's only writer role (no privilege is added
// for the system role: the usage store PgSink of U88 takes the same path). The receipt (idempotency_keys, scope ratelimit.usage, key = Batch)
// commits with the rows, so a replay adds nothing and a reused id with other rows is refused. Rows of one key in one batch merge in Go (sum,
// max): one INSERT may not hit a conflict key twice. Integer columns saturate in the database instead of failing, so a counter at its limit never
// wedges a flush; input below zero or above the column range is refused (ErrInvalid), and the cost is already whole (Record rounds it).
const (
	usageScope     = "ratelimit.usage"
	receiptDays    = 35
	maxIntColumn   = math.MaxInt32
	usageUpsertSQL = `INSERT INTO api_usage_hourly AS u (workspace_id, hour, credential_kind, credential_id, user_id, endpoint, requests, cost, max_cost, throttled, errors)
 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
 ON CONFLICT (workspace_id, hour, credential_kind, credential_id, endpoint) DO UPDATE SET
  requests = LEAST(2147483647::bigint, u.requests::bigint + EXCLUDED.requests)::int,
  cost = CASE WHEN u.cost > 9223372036854775807 - EXCLUDED.cost THEN 9223372036854775807 ELSE u.cost + EXCLUDED.cost END,
  max_cost = GREATEST(u.max_cost, EXCLUDED.max_cost),
  throttled = LEAST(2147483647::bigint, u.throttled::bigint + EXCLUDED.throttled)::int,
  errors = LEAST(2147483647::bigint, u.errors::bigint + EXCLUDED.errors)::int,
  user_id = COALESCE(EXCLUDED.user_id, u.user_id)`
)

type pgUsageKey struct {
	hour     time.Time
	kind     string
	cred     uuid.UUID
	endpoint string
}

func (r UsageRow) valid() error {
	if r.Workspace == uuid.Nil || len(r.Batch) > 255 || r.Endpoint == "" || !slices.Contains([]string{"api_key", "oauth", "app_user", "anonymous"}, r.CredKind) {
		return invalid("usage row with a missing or unknown workspace, endpoint or credential kind, or a batch id over 255 bytes")
	}
	for _, v := range []int64{r.Requests, r.Cost, r.MaxCost, r.Throttled, r.Errors} {
		if v < 0 {
			return invalid("negative usage value %d", v)
		}
	}
	for _, v := range []int64{r.Requests, r.MaxCost, r.Throttled, r.Errors} {
		if v > maxIntColumn {
			return invalid("usage value %d beyond the integer column", v)
		}
	}
	return nil
}

func (s *PgStore) AddUsage(ctx context.Context, rows []UsageRow) error {
	groups, staleRows, skewed := map[[2]string]map[pgUsageKey]UsageRow{}, map[[2]string]int{}, 0
	for _, r := range rows {
		if err := r.valid(); err != nil {
			return err
		}
		stale, skew, err := s.classify(r.Batch)
		if err != nil {
			return err
		}
		g := [2]string{r.Workspace.String(), r.Batch}
		if skew {
			skewed++
		}
		if stale {
			staleRows[g]++
			continue
		}
		if groups[g] == nil {
			groups[g] = map[pgUsageKey]UsageRow{}
		}
		k := pgUsageKey{r.Hour.UTC().Truncate(time.Hour), r.CredKind, r.CredID, r.Endpoint}
		groups[g][k] = mergeUsage(groups[g][k], r)
	}
	names := make([][2]string, 0, len(groups))
	for g := range groups {
		names = append(names, g)
	}
	sort.Slice(names, func(i, j int) bool { return fmt.Sprint(names[i]) < fmt.Sprint(names[j]) })
	for _, g := range names {
		ws := uuid.MustParse(g[0])
		err := s.d.WithTx(db.WithoutTxFence(ctx), db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
			return applyUsage(ctx, tx, ws, g[1], groups[g])
		})
		if err != nil {
			return err
		}
	}
	lost, err := s.countStaleUsage(ctx, staleRows)
	if err != nil {
		return err
	}
	s.acknowledge(lost, skewed)
	return nil
}

func mergeUsage(a, b UsageRow) UsageRow {
	if a.Workspace == uuid.Nil {
		a = UsageRow{Workspace: b.Workspace, Hour: b.Hour.UTC().Truncate(time.Hour), CredKind: b.CredKind, CredID: b.CredID, Endpoint: b.Endpoint, Batch: b.Batch}
	}
	sat := func(x, y int64) int64 { return x + min(y, math.MaxInt64-x) }
	a.Requests, a.Cost = sat(a.Requests, b.Requests), sat(a.Cost, b.Cost)
	a.Throttled, a.Errors, a.MaxCost = sat(a.Throttled, b.Throttled), sat(a.Errors, b.Errors), max(a.MaxCost, b.MaxCost)
	for _, c := range []*int64{&a.Requests, &a.Throttled, &a.Errors, &a.MaxCost} { // the integer columns saturate before they are narrowed
		*c = min(*c, maxIntColumn)
	}
	if b.UserID != uuid.Nil {
		a.UserID = b.UserID
	}
	return a
}

func applyUsage(ctx context.Context, tx db.Querier, ws uuid.UUID, batch string, rows map[pgUsageKey]UsageRow) error {
	if batch != "" {
		if done, err := claimUsage(ctx, tx, ws, batch, rows); err != nil || done {
			return err
		}
	}
	return upsertUsage(ctx, tx, ws, rows)
}
