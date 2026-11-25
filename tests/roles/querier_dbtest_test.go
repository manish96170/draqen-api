//go:build dbtest

package roles

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// connQuerier adapts a *pgx.Conn to db.Querier (the two methods the role checks use are the real ones).
type connQuerier struct{ *pgx.Conn }

func (connQuerier) SendBatch(context.Context, *pgx.Batch) pgx.BatchResults { return nil }
func (connQuerier) CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error) {
	return 0, nil
}
