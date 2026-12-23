package fieldcfg

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlLoadRows = `-- name: FcRows :many
SELECT fc.builtin_key, cd.key, fc.team_id, fc.issue_type_id, fc.is_visible, fc.required_mode, fc.required_status_ids, fc.required_status_categories,
  fc.customer_visible, fc.customer_editable, fc.edit_mode, fc.editable_by, fc.label_i18n, fc.help_i18n, fc.default_kind, fc.default_value,
  fc.group_key, fc.sort_key, fc.placement
FROM field_configs fc
LEFT JOIN custom_field_defs cd ON cd.workspace_id = fc.workspace_id AND cd.id = fc.custom_field_id
WHERE fc.workspace_id = $1 AND (fc.team_id IS NULL OR fc.team_id = $2) AND (fc.issue_type_id IS NULL OR fc.issue_type_id = $3::uuid)
ORDER BY fc.level, fc.id`
	sqlLoadDefs = `-- name: FcDefs :many
SELECT id, key, type, archived_at IS NOT NULL FROM custom_field_defs WHERE workspace_id = $1 AND entity_type = 'issue' ORDER BY key`
)

// PgLoader is the Loader over field_configs and custom_field_defs.
type PgLoader struct{}

var _ Loader = PgLoader{}

func (PgLoader) Rows(ctx context.Context, q db.Querier, ws, team uuid.UUID, issueType *uuid.UUID) ([]Row, error) {
	rows, err := q.Query(ctx, sqlLoadRows, ws, team, issueType)
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: read field configs: %w", err)
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var r Row
		var bk, ck *string
		if err = rows.Scan(&bk, &ck, &r.Team, &r.IssueType, &r.IsVisible, &r.RequiredMode, &r.RequiredStatusIDs, &r.RequiredStatusCategories,
			&r.CustomerVisible, &r.CustomerEditable, &r.EditMode, &r.EditableBy, &r.LabelI18n, &r.HelpI18n, &r.DefaultKind, &r.DefaultValue,
			&r.GroupKey, &r.SortKey, &r.Placement); err != nil {
			return nil, fmt.Errorf("fieldcfg: scan field config: %w", err)
		}
		switch {
		case bk != nil:
			r.Field = BuiltinRef(*bk)
		case ck != nil:
			r.Field = CustomRef(*ck)
		default:
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgLoader) Defs(ctx context.Context, q db.Querier, ws uuid.UUID) ([]CustomDef, error) {
	rows, err := q.Query(ctx, sqlLoadDefs, ws)
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: read field definitions: %w", err)
	}
	defer rows.Close()
	var out []CustomDef
	for rows.Next() {
		var d CustomDef
		if err = rows.Scan(&d.ID, &d.Key, &d.Type, &d.Archived); err != nil {
			return nil, fmt.Errorf("fieldcfg: scan field definition: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
