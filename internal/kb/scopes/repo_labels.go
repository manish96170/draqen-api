// kb:authoring

package scopes

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Labels returns the display name of each scope (the customer name or the tier name). A customer that is deleted or merged away, and an id
// that is unknown, has no entry, so its name is never shown.
func Labels(ctx context.Context, q db.Querier, ws uuid.UUID, rows []kb.Scope) (map[Ref]string, error) {
	var custs, tiers []uuid.UUID
	for _, r := range rows {
		if r.ScopeType == kb.ScopeCustomer {
			custs = append(custs, r.ScopeID)
		} else {
			tiers = append(tiers, r.ScopeID)
		}
	}
	out := map[Ref]string{}
	rs, err := q.Query(ctx, sqlScopeLabels, ws, custs, tiers)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	for rs.Next() {
		var typ, name string
		var id uuid.UUID
		if err = rs.Scan(&typ, &id, &name); err != nil {
			return nil, err
		}
		out[Ref{Type: kb.ScopeType(typ), ID: id}] = name
	}
	return out, rs.Err()
}
