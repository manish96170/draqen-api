package fieldcfg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const (
	sqlMxInsert = `-- name: FcMxInsert :exec
INSERT INTO field_configs (id, workspace_id, builtin_key, custom_field_id, team_id, issue_type_id, is_visible, required_mode, required_status_ids,
  required_status_categories, customer_visible, customer_editable, edit_mode, editable_by, label_i18n, help_i18n, default_kind, default_value,
  group_key, sort_key, placement)
SELECT $1, $2, $3, cd.id, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21
FROM (SELECT 1) one LEFT JOIN custom_field_defs cd ON cd.workspace_id = $2 AND cd.key = $4 AND cd.archived_at IS NULL
WHERE ($3::text IS NOT NULL) <> ($4::text IS NOT NULL) AND ($4::text IS NULL OR cd.id IS NOT NULL)`
	sqlMxUpdate = `-- name: FcMxUpdate :execrows
UPDATE field_configs SET is_visible = $4, required_mode = $5, required_status_ids = $6, required_status_categories = $7, customer_visible = $8,
  customer_editable = $9, edit_mode = $10, editable_by = $11, label_i18n = $12, help_i18n = $13, default_kind = $14, default_value = $15,
  group_key = $16, sort_key = $17, placement = $18, version = $3 + 1
WHERE workspace_id = $1 AND id = $2 AND version = $3`
	sqlMxDelete = `-- name: FcMxDelete :execrows
DELETE FROM field_configs WHERE workspace_id = $1 AND id = $2`
)

func nilIfEmpty[T any](s []T) any {
	if len(s) == 0 {
		return nil
	}
	return s
}

func nilMap[K comparable, V any](m map[K]V) any {
	if len(m) == 0 {
		return nil
	}
	return m
}

func nilRaw(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

func attrs(r *Row) []any {
	return []any{r.IsVisible, r.RequiredMode, nilIfEmpty(r.RequiredStatusIDs), nilIfEmpty(r.RequiredStatusCategories), r.CustomerVisible,
		r.CustomerEditable, r.EditMode, r.EditableBy, nilMap(r.LabelI18n), nilMap(r.HelpI18n), r.DefaultKind, nilRaw(r.DefaultValue),
		r.GroupKey, r.SortKey, nilMap(r.Placement)}
}

// Write applies a plan inside the publish transaction. Every statement filters by workspace; an update or delete that touches no row (changed
// or removed since the live read, which the engine's locks make impossible) rolls the publish back.
func (PgStore) Write(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan) error {
	var b pgx.Batch
	var expect []int64
	for _, c := range p.Delete {
		b.Queue(sqlMxDelete, ws, c.ID)
		expect = append(expect, 1)
	}
	for _, c := range p.Update {
		b.Queue(sqlMxUpdate, append([]any{ws, c.ID, c.Version}, attrs(c.New)...)...)
		expect = append(expect, 1)
	}
	for _, c := range p.Insert {
		var bk, ck *string
		if len(c.New.Field) > 8 && c.New.Field[:8] == "builtin:" {
			k := c.New.Field[8:]
			bk = &k
		} else {
			k := c.New.Field[len("custom:"):]
			ck = &k
		}
		b.Queue(sqlMxInsert, append([]any{c.ID, ws, bk, ck, c.New.Team, c.New.IssueType}, attrs(c.New)...)...)
		expect = append(expect, 1)
	}
	if len(expect) == 0 {
		return nil
	}
	br := tx.SendBatch(ctx, &b)
	for i, want := range expect {
		tag, err := br.Exec()
		if err != nil {
			_ = br.Close()
			return fmt.Errorf("fieldcfg: write statement %d: %w", i, err)
		}
		if tag.RowsAffected() != want {
			_ = br.Close()
			return fmt.Errorf("fieldcfg: write statement %d touched %d rows", i, tag.RowsAffected())
		}
	}
	return br.Close()
}
