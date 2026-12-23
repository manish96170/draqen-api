package fieldcfg

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const sqlCombos = `-- name: FcCombos :many
SELECT t.id, NULL::uuid FROM teams t WHERE t.workspace_id = $1 AND t.deleted_at IS NULL
UNION ALL
SELECT ti.team_id, ti.issue_type_id FROM team_issue_types ti
JOIN teams t ON t.workspace_id = ti.workspace_id AND t.id = ti.team_id AND t.deleted_at IS NULL
WHERE ti.workspace_id = $1 AND ti.enabled`

// PgCombos is Combos over teams and team_issue_types.
type PgCombos struct{}

var _ Combos = PgCombos{}

func (PgCombos) List(ctx context.Context, q db.Querier, ws uuid.UUID) ([]Combo, error) {
	rows, err := q.Query(ctx, sqlCombos, ws)
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: list combos: %w", err)
	}
	defer rows.Close()
	var out []Combo
	for rows.Next() {
		var c Combo
		if err = rows.Scan(&c.TeamID, &c.IssueTypeID); err != nil {
			return nil, fmt.Errorf("fieldcfg: scan combo: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
