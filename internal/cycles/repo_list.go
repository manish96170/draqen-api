package cycles

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// cursor is the opaque keyset position: the last row's (starts_at, id). It carries the order so a token is not replayed under the other one.
type cursor struct {
	S time.Time `json:"s"`
	I uuid.UUID `json:"i"`
	O Order     `json:"o"`
}

func encodeCursor(c Cycle, o Order) string {
	b, _ := json.Marshal(cursor{S: c.StartsAt.UTC(), I: c.ID, O: o})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string, o Order) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, ErrBadCursor
	}
	var c cursor
	if json.Unmarshal(b, &c) != nil || c.O != o || c.I == uuid.Nil {
		return nil, ErrBadCursor
	}
	return &c, nil
}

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
func (PgStore) List(ctx context.Context, q db.Querier, ws uuid.UUID, in ListQuery) (Page[Cycle], error) {
	o, n, states, err := normalize(in)
	if err != nil {
		return Page[Cycle]{}, err
	}
	cur, err := decodeCursor(in.After, o)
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
		page.EndCursor = encodeCursor(page.Nodes[k-1], o)
	}
	return page, nil
}
