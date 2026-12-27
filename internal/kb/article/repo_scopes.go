// kb:authoring

package article

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

var _ ScopeStore = PgStore{}

func (PgStore) BumpVersion(ctx context.Context, q db.Querier, ws, id uuid.UUID) (v int, err error) {
	err = q.QueryRow(ctx, sqlBumpVersion, ws, id).Scan(&v)
	return v, missing(err)
}

func (PgStore) ScopeLabels(ctx context.Context, q db.Querier, ws uuid.UUID, rows []kb.Scope) (map[uuid.UUID]string, error) {
	var custs, tiers []uuid.UUID
	for _, r := range rows {
		if r.ScopeType == kb.ScopeCustomer {
			custs = append(custs, r.ScopeID)
		} else {
			tiers = append(tiers, r.ScopeID)
		}
	}
	out := map[uuid.UUID]string{}
	rs, err := q.Query(ctx, sqlScopeLabels, ws, custs, tiers)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var id uuid.UUID
		var name string
		if err = rs.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rs.Err()
}
