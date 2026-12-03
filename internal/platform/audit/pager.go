package audit

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// eachWorkspace walks every workspace the query returns, in workspace id order, cfg.MaxWorkspaces per page, and calls fn for each; fn returns
// false to stop. Every run visits every workspace: a workspace that fails on each run (a poison row, a conflicting anchor object) can slow a run
// down but can never fill the page and starve the healthy ones behind it.
func eachWorkspace(ctx context.Context, d db.DB, cfg Config, query string, fn func(uuid.UUID) bool) error {
	after := uuid.Nil
	for {
		var ids []uuid.UUID
		err := d.WithTx(ctx, sysTx(cfg), func(ctx context.Context, tx db.Tx) error {
			ids = ids[:0]
			rows, err := tx.Query(ctx, query, cfg.MaxWorkspaces, after)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id uuid.UUID
				if err := rows.Scan(&id); err != nil {
					return err
				}
				ids = append(ids, id)
			}
			return rows.Err()
		})
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !fn(id) {
				return nil
			}
		}
		if len(ids) < cfg.MaxWorkspaces {
			return nil
		}
		after = ids[len(ids)-1]
	}
}
