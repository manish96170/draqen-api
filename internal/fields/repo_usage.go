package fields

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlCountValues = `-- name: FdCountValues :one
SELECT count(*) FROM (SELECT 1 FROM issues WHERE workspace_id = $1 AND deleted_at IS NULL AND custom ? $2::text LIMIT $3) t`
	sqlRefs = `-- name: FdRefs :many
SELECT referrer_type, referrer_id, ref_path FROM config_references
WHERE workspace_id = $1 AND target_type = 'field' AND target_id = $2 ORDER BY referrer_type, referrer_id, ref_path LIMIT $3`
	sqlLayers = `-- name: FdLayers :many
SELECT level, team_id, issue_type_id FROM field_configs WHERE workspace_id = $1 AND custom_field_id = $2 ORDER BY level, id LIMIT $3`
)

// CountValues counts issues of the workspace that hold a value of the field, at most cap rows. Project fields live in projects.custom and
// are not counted here (issues only): they report zero until the projects module offers a reader.
// visibility:exempt a count of how many issues hold a value, no row or title is returned; the admin atom field.usage.read governs it
func (PgStore) CountValues(ctx context.Context, q db.Querier, ws uuid.UUID, d Def, cap int) (int, error) {
	if d.EntityType != "issue" {
		return 0, nil
	}
	var n int
	err := q.QueryRow(ctx, sqlCountValues, ws, d.ID.String(), cap).Scan(&n)
	return n, err
}

func (PgStore) References(ctx context.Context, q db.Querier, ws, id uuid.UUID, limit int) ([]Reference, error) {
	rows, err := q.Query(ctx, sqlRefs, ws, id, limit)
	if err != nil {
		return nil, fmt.Errorf("fields: read references: %w", err)
	}
	defer rows.Close()
	var out []Reference
	for rows.Next() {
		var r Reference
		if err = rows.Scan(&r.ReferrerType, &r.ReferrerID, &r.RefPath); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgStore) Layers(ctx context.Context, q db.Querier, ws, id uuid.UUID, limit int) ([]Layer, error) {
	rows, err := q.Query(ctx, sqlLayers, ws, id, limit)
	if err != nil {
		return nil, fmt.Errorf("fields: read layers: %w", err)
	}
	defer rows.Close()
	var out []Layer
	for rows.Next() {
		var lvl int16
		var l Layer
		if err = rows.Scan(&lvl, &l.TeamID, &l.IssueTypeID); err != nil {
			return nil, err
		}
		l.Scope = [...]string{"workspace", "team", "issue_type", "team_type"}[lvl&3]
		out = append(out, l)
	}
	return out, rows.Err()
}
