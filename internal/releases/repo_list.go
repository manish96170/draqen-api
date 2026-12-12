package releases

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const listVersions = "versions"

// List returns one keyset page ordered by (sort_key, id). It reads first+1 rows to know whether another page follows. Archived versions are
// left out unless asked for (the contract's include_archived); a state filter naming archived does not need the flag.
func (PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery) (Page[Version], error) {
	n, err := pageSize(in.First)
	if err != nil {
		return Page[Version]{}, err
	}
	cur, err := decodeCursor(in.After, listVersions)
	if err != nil {
		return Page[Version]{}, err
	}
	var states []string
	archived := in.IncludeArchived
	for _, s := range in.States {
		if !s.Valid() {
			return Page[Version]{}, ErrBadQuery
		}
		states = append(states, string(s))
		archived = archived || s == StateArchived
	}
	var key *string
	var id *uuid.UUID
	if cur != nil {
		key, id = &cur.K, &cur.I
	}
	rows, err := q.Query(ctx, sqlList, ws, in.TeamID, in.ProjectID, states, archived, strings.TrimSpace(in.Q), key, id, n+1, in.Viewer)
	if err != nil {
		return Page[Version]{}, err
	}
	defer rows.Close()
	var page Page[Version]
	for rows.Next() {
		v, serr := scanVersion(rows)
		if serr != nil {
			return Page[Version]{}, serr
		}
		page.Nodes = append(page.Nodes, v)
	}
	if err := rows.Err(); err != nil {
		return Page[Version]{}, err
	}
	if len(page.Nodes) > n {
		page.Nodes, page.HasNext = page.Nodes[:n], true
	}
	if k := len(page.Nodes); k > 0 {
		last := page.Nodes[k-1]
		page.EndCursor = encodeCursor(last.SortKey, last.ID, listVersions)
	}
	return page, nil
}
