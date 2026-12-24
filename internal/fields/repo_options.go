package fields

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlOptions = `-- name: FdOptions :many
SELECT field_id, id, key, label_i18n, color, sort_key, archived_at FROM custom_field_options
WHERE workspace_id = $1 AND field_id = ANY($2::uuid[]) ORDER BY field_id, sort_key, id`
	sqlOptInsert = `-- name: FdOptInsert :exec
INSERT INTO custom_field_options (id, workspace_id, field_id, key, label_i18n, color, sort_key, archived_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	sqlOptUpdate = `-- name: FdOptUpdate :exec
UPDATE custom_field_options SET label_i18n = $3, color = $4, sort_key = $5, archived_at = $6 WHERE workspace_id = $1 AND id = $2`
)

func (PgStore) Options(ctx context.Context, q db.Querier, ws uuid.UUID, fields []uuid.UUID) (map[uuid.UUID][]Option, error) {
	rows, err := q.Query(ctx, sqlOptions, ws, fields)
	if err != nil {
		return nil, fmt.Errorf("fields: read options: %w", err)
	}
	defer rows.Close()
	out := map[uuid.UUID][]Option{}
	for rows.Next() {
		var f uuid.UUID
		var o Option
		var label []byte
		if err = rows.Scan(&f, &o.ID, &o.Key, &label, &o.Color, &o.SortKey, &o.ArchivedAt); err != nil {
			return nil, fmt.Errorf("fields: scan option: %w", err)
		}
		if err = json.Unmarshal(label, &o.LabelI18n); err != nil {
			return nil, fmt.Errorf("fields: stored option label: %w", err)
		}
		out[f] = append(out[f], o)
	}
	return out, rows.Err()
}

func (PgStore) InsertOption(ctx context.Context, q db.Querier, ws, field uuid.UUID, o Option) error {
	label, _ := json.Marshal(o.LabelI18n)
	_, err := q.Exec(ctx, sqlOptInsert, o.ID, ws, field, o.Key, label, o.Color, o.SortKey, o.ArchivedAt)
	return err
}

func (PgStore) UpdateOption(ctx context.Context, q db.Querier, ws uuid.UUID, o Option) error {
	label, _ := json.Marshal(o.LabelI18n)
	_, err := q.Exec(ctx, sqlOptUpdate, ws, o.ID, label, o.Color, o.SortKey, o.ArchivedAt)
	return err
}
