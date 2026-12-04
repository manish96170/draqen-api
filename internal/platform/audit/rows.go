package audit

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func scanRow(rows pgx.Rows, chained bool) (Row, error) {
	var r Row
	dst := []any{&r.ID, &r.CreatedAt, &r.WorkspaceID, &r.PayloadHash, &r.ActorType, &r.ActorID, &r.OnBehalfOfUserID, &r.Action, &r.Level,
		&r.Category, &r.TargetType, &r.TargetID, &r.Outcome, &r.Metadata}
	var seq *int64
	if chained {
		dst = append(dst, &seq, &r.PrevHash, &r.RowHash)
	}
	if err := rows.Scan(dst...); err != nil {
		return Row{}, err
	}
	if seq != nil {
		r.Seq = *seq
	}
	return r, nil
}

func readUnsealed(ctx context.Context, q db.Querier, ws uuid.UUID, limit int) ([]Row, error) {
	rows, err := q.Query(ctx, qUnsealed, ws, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		r, err := scanRow(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
