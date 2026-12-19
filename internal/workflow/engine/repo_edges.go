package engine

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

func loadEdges(ctx context.Context, q db.Querier, ws, wf uuid.UUID) ([]*Edge, error) {
	rows, err := q.Query(ctx, sqlEdges, ws, wf)
	if err != nil {
		return nil, fmt.Errorf("workflow: load edges: %w", err)
	}
	defer rows.Close()
	var out []*Edge
	byID := map[uuid.UUID]*Edge{}
	for rows.Next() {
		var (
			id, to       uuid.UUID
			from         *uuid.UUID
			restricted   bool
			typ, mt, eff *string
			role, group  *uuid.UUID
		)
		if err = rows.Scan(&id, &from, &to, &restricted, &typ, &role, &group, &mt, &eff); err != nil {
			return nil, fmt.Errorf("workflow: scan edge: %w", err)
		}
		e := byID[id]
		if e == nil {
			e = &Edge{ID: id, From: from, To: to, Restricted: restricted}
			byID[id] = e
			out = append(out, e)
		}
		if typ == nil {
			continue
		}
		sub := Subject{Kind: *typ, ID: firstID(role, group), Effect: *eff}
		if mt != nil {
			sub.MemberType = *mt
		}
		e.Subjects = append(e.Subjects, sub)
	}
	return out, rows.Err()
}
