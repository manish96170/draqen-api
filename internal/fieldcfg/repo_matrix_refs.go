package fieldcfg

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/ids"
)

const (
	sqlRefDrop = `-- name: FcRefDrop :exec
DELETE FROM config_references WHERE workspace_id = $1 AND referrer_type = 'field_config' AND referrer_id = ANY($2::uuid[])`
	sqlRefAdd = `-- name: FcRefAdd :exec
INSERT INTO config_references (id, workspace_id, referrer_type, referrer_id, target_type, target_id, ref_path)
VALUES ($1, $2, 'field_config', $3, $4, $5, $6) ON CONFLICT ON CONSTRAINT uq_config_references_ref DO NOTHING`
)

// Refs rewrites the config_references of every row the plan inserts, updates or deletes: the statuses of required_status_ids and the custom field
// of the row (F06 8.7). Role and group ids of editable_by are service-validated, the references table has no target type for them.
func (PgStore) Refs(ctx context.Context, tx db.Tx, ws uuid.UUID, p Plan, f Facts) error {
	var drop []uuid.UUID
	var b pgx.Batch
	n := 0
	for _, c := range p.Delete {
		drop = append(drop, c.ID)
	}
	for _, g := range [][]Change{p.Update, p.Insert} {
		for _, c := range g {
			drop = append(drop, c.ID)
		}
	}
	if len(drop) == 0 {
		return nil
	}
	b.Queue(sqlRefDrop, ws, drop)
	n++
	for _, g := range [][]Change{p.Update, p.Insert} {
		for _, c := range g {
			if fact := f.Fields[c.New.Field]; fact.Kind == KindCustom && fact.ID != uuid.Nil {
				b.Queue(sqlRefAdd, ids.New(), ws, c.ID, "field", fact.ID, "/field")
				n++
			}
			for i, s := range c.New.RequiredStatusIDs {
				b.Queue(sqlRefAdd, ids.New(), ws, c.ID, "status", s, fmt.Sprintf("/required_status_ids/%d", i))
				n++
			}
		}
	}
	br := tx.SendBatch(ctx, &b)
	for i := 0; i < n; i++ {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return fmt.Errorf("fieldcfg: references statement %d: %w", i, err)
		}
	}
	return br.Close()
}
