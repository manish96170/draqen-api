package ratelimit

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type apiUsage struct {
	W  string  `json:"w"`
	H  string  `json:"h"`
	CK string  `json:"ck"`
	CI string  `json:"ci"`
	U  *string `json:"u"`
	EP string  `json:"ep"`
	RQ int64   `json:"rq"`
	CO int64   `json:"co"`
	MX int64   `json:"mx"`
	TH int64   `json:"th"`
	ER int64   `json:"er"`
}

const apiUsageSQL = `SELECT ops.limiter_add_usage($1::uuid, $2::jsonb)`

// AddUsageTx writes api_usage_hourly in the request transaction of ctx and nowhere else: the rows commit or roll back with the request, the receipt of the batch
// is written in the same transaction, and every row must belong to the workspace of that transaction (ErrInvalid otherwise, nothing written). Rows of one key merge
// in Go before the call (sum, max). At most MaxTxItems distinct rows and one Batch per call; the batch id must be a UUIDv7 (or empty: no receipt).
func (s *APIStore) AddUsageTx(ctx context.Context, rows []UsageRow) error {
	if len(rows) == 0 {
		return nil
	}
	merged := map[pgUsageKey]UsageRow{}
	for _, r := range rows {
		if err := r.valid(); err != nil {
			return err
		}
		if r.Batch != rows[0].Batch || r.Workspace != rows[0].Workspace {
			return invalid("one call carries one workspace and one batch id")
		}
		k := pgUsageKey{r.Hour.UTC().Truncate(time.Hour), r.CredKind, r.CredID, r.Endpoint}
		merged[k] = mergeUsage(merged[k], r)
	}
	if len(merged) > MaxTxItems {
		return invalid("%d usage rows in one call, at most %d", len(merged), MaxTxItems)
	}
	batch, err := batchArg(rows[0].Batch)
	if err != nil {
		return err
	}
	ws, q, err := txScope(ctx)
	if err != nil {
		return err
	}
	if rows[0].Workspace != ws {
		return invalid("usage rows of workspace %s in the transaction of workspace %s", rows[0].Workspace, ws)
	}
	raw, err := usageJSON(ws, merged)
	if err != nil {
		return err
	}
	b := &pgx.Batch{}
	queue(b, apiUsageSQL, batch, string(raw))
	br := q.SendBatch(ctx, b)
	var outcome string
	err = br.QueryRow().Scan(&outcome)
	if cerr := br.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return err
	case outcome == "stale":
		return ErrStaleBatch
	case outcome == "mismatch":
		return ErrBatchMismatch
	}
	return nil
}

func usageJSON(ws uuid.UUID, merged map[pgUsageKey]UsageRow) ([]byte, error) {
	out := make([]apiUsage, 0, len(merged))
	for _, k := range sortedUsage(merged) {
		r := merged[k]
		u := apiUsage{W: ws.String(), H: k.hour.Format(time.RFC3339), CK: k.kind, CI: k.cred.String(), EP: k.endpoint, RQ: r.Requests, CO: r.Cost, MX: r.MaxCost, TH: r.Throttled, ER: r.Errors}
		if r.UserID != uuid.Nil {
			s := r.UserID.String()
			u.U = &s
		}
		out = append(out, u)
	}
	return json.Marshal(out)
}
