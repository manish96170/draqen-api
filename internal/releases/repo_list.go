package releases

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

const listVersions = "versions"

func uuidStr(u *uuid.UUID) string {
	if u == nil {
		return "-"
	}
	return u.String()
}

// List returns one keyset page ordered by (sort_key, id). It reads first+1 rows to know whether another page follows. Archived versions are
// left out unless asked for (the contract's include_archived); a state filter naming archived does not need the flag.
func (st PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery) (Page[Version], error) {
	n, err := pageSize(in.First)
	if err != nil {
		return Page[Version]{}, err
	}
	if st.Ring == nil {
		return Page[Version]{}, ErrNoCursorKey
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
	bind := binding(ws, listVersions, uuidStr(in.TeamID), uuidStr(in.ProjectID), strings.Join(states, ","), strconv.FormatBool(archived),
		strconv.Itoa(len(strings.TrimSpace(in.Q)))+":"+strings.TrimSpace(in.Q), uuidStr(in.Viewer))
	cur, err := decodeCursor(st.Ring, listVersions, in.After, bind)
	if err != nil {
		return Page[Version]{}, err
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
		if page.EndCursor, err = encodeCursor(st.Ring, listVersions, last.SortKey, last.ID, bind); err != nil {
			return Page[Version]{}, err
		}
	}
	return page, nil
}
