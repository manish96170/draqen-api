package cycles

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

var _ RegionalReader = PgStore{}

// WorkspaceTimezone is workspace_regional.timezone of the workspace of the transaction (RLS isolates it; ws is named as well). A workspace without a row
// has no configured zone: it is UTC, the column default.
func (PgStore) WorkspaceTimezone(ctx context.Context, q db.Querier, ws uuid.UUID) (string, error) {
	rows, err := q.Query(ctx, sqlWorkspaceTimezone, ws)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if !rows.Next() {
		return "UTC", rows.Err()
	}
	var tz string
	if err := rows.Scan(&tz); err != nil {
		return "", err
	}
	return tz, rows.Err()
}
