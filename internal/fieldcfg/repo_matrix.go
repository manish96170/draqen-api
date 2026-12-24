package fieldcfg

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlMxRows = `-- name: FcMxRows :many
SELECT fc.id, fc.version, fc.builtin_key, cd.key, fc.team_id, fc.issue_type_id, fc.is_visible, fc.required_mode, fc.required_status_ids,
  fc.required_status_categories, fc.customer_visible, fc.customer_editable, fc.edit_mode, fc.editable_by, fc.label_i18n, fc.help_i18n,
  fc.default_kind, fc.default_value, fc.group_key, fc.sort_key, fc.placement
FROM field_configs fc
LEFT JOIN custom_field_defs cd ON cd.workspace_id = fc.workspace_id AND cd.id = fc.custom_field_id
WHERE fc.workspace_id = $1 ORDER BY fc.level, fc.id LIMIT 8001`
	sqlMxDefs = `-- name: FcMxDefs :many
SELECT id, key, type, archived_at IS NOT NULL, is_role_field, type_config, name_i18n FROM custom_field_defs
WHERE workspace_id = $1 AND entity_type = 'issue' ORDER BY key LIMIT 1001`
	sqlMxScope = `-- name: FcMxScope :one
SELECT (SELECT count(*) FROM teams WHERE workspace_id = $1 AND id = $2::uuid AND deleted_at IS NULL) +
  (SELECT count(*) FROM issue_types WHERE workspace_id = $1 AND id = $3::uuid AND archived_at IS NULL)`
	sqlMxMissing = `-- name: FcMxMissing :one
SELECT count(*) FROM (SELECT 1 FROM issues WHERE workspace_id = $1 AND deleted_at IS NULL AND ($2::uuid IS NULL OR team_id = $2)
  AND ($3::uuid IS NULL OR issue_type_id = $3) AND (custom->>$4 IS NULL OR custom->>$4 = '') LIMIT $5) t`
)

// PgStore is the Store over field_configs, config_drafts and config_versions.
type PgStore struct{}

var _ Store = PgStore{}

func (PgStore) Rows(ctx context.Context, q db.Querier, ws uuid.UUID) ([]LiveRow, error) {
	rows, err := q.Query(ctx, sqlMxRows, ws)
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: read rows: %w", err)
	}
	defer rows.Close()
	var out []LiveRow
	for rows.Next() {
		var r LiveRow
		var bk, ck *string
		if err = rows.Scan(&r.ID, &r.Version, &bk, &ck, &r.Team, &r.IssueType, &r.IsVisible, &r.RequiredMode, &r.RequiredStatusIDs,
			&r.RequiredStatusCategories, &r.CustomerVisible, &r.CustomerEditable, &r.EditMode, &r.EditableBy, &r.LabelI18n, &r.HelpI18n,
			&r.DefaultKind, &r.DefaultValue, &r.GroupKey, &r.SortKey, &r.Placement); err != nil {
			return nil, fmt.Errorf("fieldcfg: scan row: %w", err)
		}
		switch {
		case bk != nil:
			r.Field = BuiltinRef(*bk)
		case ck != nil:
			r.Field = CustomRef(*ck)
		default:
			return nil, fmt.Errorf("fieldcfg: row %s names no field", r.ID)
		}
		out = append(out, r)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > MaxRows {
		return nil, fmt.Errorf("fieldcfg: more than %d rows", MaxRows)
	}
	return out, nil
}

func (PgStore) Defs(ctx context.Context, q db.Querier, ws uuid.UUID) ([]DefInfo, error) {
	rows, err := q.Query(ctx, sqlMxDefs, ws)
	if err != nil {
		return nil, fmt.Errorf("fieldcfg: read definitions: %w", err)
	}
	defer rows.Close()
	var out []DefInfo
	for rows.Next() {
		var d DefInfo
		if err = rows.Scan(&d.ID, &d.Key, &d.Type, &d.Archived, &d.IsRole, &d.TypeConfig, &d.NameI18n); err != nil {
			return nil, fmt.Errorf("fieldcfg: scan definition: %w", err)
		}
		out = append(out, d)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > 1000 {
		return nil, fmt.Errorf("fieldcfg: more than 1000 definitions")
	}
	return out, nil
}

// ScopeExists is true when the live team and type the scope names exist in the workspace.
func (PgStore) ScopeExists(ctx context.Context, q db.Querier, ws uuid.UUID, sc ScopeRef) (bool, error) {
	want := 0
	if sc.Team != nil {
		want++
	}
	if sc.IssueType != nil {
		want++
	}
	var n int
	if err := q.QueryRow(ctx, sqlMxScope, ws, sc.Team, sc.IssueType).Scan(&n); err != nil {
		return false, err
	}
	return n == want, nil
}

// CountMissing counts issues of the scope without a value of the custom field, at most limit rows (visibility:exempt, a count only).
// visibility:exempt a count of how many issues lack a value, no row or title is returned; field.config.publish governs it
func (PgStore) CountMissing(ctx context.Context, q db.Querier, ws, field uuid.UUID, team, typ *uuid.UUID, limit int) (int, error) {
	var n int
	err := q.QueryRow(ctx, sqlMxMissing, ws, team, typ, field.String(), limit).Scan(&n)
	return n, err
}
