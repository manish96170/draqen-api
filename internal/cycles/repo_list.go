package cycles

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// normalize validates q and returns the order and page size with defaults applied.
func normalize(q ListQuery) (Order, int, []string, error) {
	o := q.Order
	if o == "" {
		o = OrderStartsDesc
	}
	if o != OrderStartsDesc && o != OrderStartsAsc {
		return "", 0, nil, ErrBadQuery
	}
	n := q.First
	if n == 0 {
		n = DefaultPageSize
	}
	if n < 1 || n > MaxPageSize || q.TeamID == uuid.Nil {
		return "", 0, nil, ErrBadQuery
	}
	var states []string
	for _, s := range q.States {
		if !s.Valid() {
			return "", 0, nil, ErrBadQuery
		}
		states = append(states, string(s))
	}
	return o, n, states, nil
}

// queryList picks one of the four constant statements (each call site passes a constant, as neonlint requires).
func queryList(ctx context.Context, q db.Querier, o Order, deleted bool, args ...any) (pgx.Rows, error) {
	switch {
	case o == OrderStartsAsc && deleted:
		return q.Query(ctx, sqlListAscDel, args...)
	case o == OrderStartsAsc:
		return q.Query(ctx, sqlListAsc, args...)
	case deleted:
		return q.Query(ctx, sqlListDescDel, args...)
	}
	return q.Query(ctx, sqlListDesc, args...)
}

// List returns one keyset page ordered by (starts_at, id). It reads first+1 rows to know whether another page follows.
func (st PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery) (Page[Cycle], error) {
	o, n, states, err := normalize(in)
	if err != nil {
		return Page[Cycle]{}, err
	}
	if st.Ring == nil {
		return Page[Cycle]{}, ErrNoCursorKey
	}
	bind := binding(ws, in.TeamID, o)
	cur, err := decodeCursor(st.Ring, in.After, bind)
	if err != nil {
		return Page[Cycle]{}, err
	}
	var after *time.Time
	var afterID *uuid.UUID
	if cur != nil {
		after, afterID = &cur.S, &cur.I
	}
	rows, err := queryList(ctx, q, o, in.IncludeDeleted, ws, in.TeamID, clock.From(ctx).Now(), states, after, afterID, n+1)
	if err != nil {
		return Page[Cycle]{}, err
	}
	defer rows.Close()
	var page Page[Cycle]
	for rows.Next() {
		c, serr := scanCycle(rows)
		if serr != nil {
			return Page[Cycle]{}, serr
		}
		page.Nodes = append(page.Nodes, c)
	}
	if err := rows.Err(); err != nil {
		return Page[Cycle]{}, err
	}
	if len(page.Nodes) > n {
		page.Nodes, page.HasNext = page.Nodes[:n], true
	}
	if k := len(page.Nodes); k > 0 {
		if page.EndCursor, err = encodeCursor(st.Ring, page.Nodes[k-1], bind); err != nil {
			return Page[Cycle]{}, err
		}
	}
	return page, nil
}
