package customers

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
	"github.com/manish96170/draqen-api/internal/platform/visibility"
)

// List reads one page: customers the composed predicate lets through, not merged away, not archived unless asked, with the filters, after the cursor.
// It returns the rows and, per row, the cursor position (the sort value as text) for the next page.
func (PgStore) List(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in ListSpec) ([]Customer, []Cursor, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomRead, Entity: "customer", Alias: "c", Mode: visibility.List})
	if err != nil {
		return nil, nil, err
	}
	if comp.DenyAll() {
		return nil, nil, forbidden()
	}
	if in.After != nil {
		if err = resolveCursor(ctx, q, comp.Predicate(), in.Order, in.After); err != nil {
			return nil, nil, err
		}
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string { return listSQL(b, comp.Predicate(), in) }), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []Customer
	var curs []Cursor
	for rows.Next() {
		c, cur, err := scanListRow(rows)
		if err != nil {
			return nil, nil, err
		}
		out, curs = append(out, c), append(curs, cur)
	}
	return out, curs, rows.Err()
}

func listSQL(b *sqlb.Builder, vis sqlb.Fragment, in ListSpec) string {
	o := in.Order
	where := append([]string{vis.Write(b)}, listFilters(b, in)...)
	if in.After != nil {
		where = append(where, after(b, o, *in.After))
	}
	return "SELECT " + cols + ", (" + o.Expr + ")::text FROM customers c WHERE " + strings.Join(where, " AND ") + " ORDER BY " + orderBy(o) + " LIMIT " + b.Arg(in.Limit)
}

// resolveCursor fills the sort value of the cursor row (the cursor carries only its id) from the row itself, inside the page's transaction, under RLS
// and the composed visibility predicate. A row that is gone or no longer visible is a stale cursor; a row that changed since is read as it is now.
func resolveCursor(ctx context.Context, q db.Querier, vis sqlb.Fragment, o Order, c *Cursor) error {
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT (" + o.Expr + ")::text FROM customers c WHERE " + vis.Write(b) + " AND c.id = " + b.Arg(c.ID)
	}), 1)
	var v *string
	err := q.QueryRow(ctx, stmt, args...).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return CursorStale()
	}
	if err != nil {
		return err
	}
	c.Null = v == nil
	if v != nil {
		c.Val = *v
	}
	return nil
}

// CountCap is the bound of total_count (RULE-72): the count stops at CountCap + 1 rows and says so.
const CountCap = 100000

// Count is the total of the same filter without the cursor, bounded: at most CountCap rows are counted; capped is true when there are more.
func (PgStore) Count(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in ListSpec) (int, bool, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomRead, Entity: "customer", Alias: "c", Mode: visibility.Count})
	if err != nil {
		return 0, false, err
	}
	if comp.DenyAll() {
		return 0, false, forbidden()
	}
	in.After = nil
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT count(*) FROM (SELECT 1 FROM customers c WHERE " + strings.Join(append([]string{comp.Predicate().Write(b)}, listFilters(b, in)...), " AND ") +
			" LIMIT " + strconv.Itoa(CountCap+1) + ") s"
	}), 1)
	var n int
	if err = q.QueryRow(ctx, stmt, args...).Scan(&n); err != nil {
		return 0, false, err
	}
	if n > CountCap {
		return CountCap, true, nil
	}
	return n, false, nil
}

func listFilters(b *sqlb.Builder, in ListSpec) []string {
	f := in.Query.Filter
	w := []string{"c.merged_into_customer_id IS NULL"}
	if !in.Query.IncludeArchived {
		w = append(w, "c.archived_at IS NULL")
	}
	if len(f.Statuses) > 0 {
		w = append(w, "c.status = ANY("+b.Arg(f.Statuses)+"::text[])")
	}
	if len(f.TierIDs) > 0 {
		w = append(w, "c.tier_id = ANY("+b.Arg(uuidStrings(f.TierIDs))+"::uuid[])")
	}
	if len(f.OwnerIDs) > 0 {
		w = append(w, "c.owner_id = ANY("+b.Arg(uuidStrings(f.OwnerIDs))+"::uuid[])")
	}
	if len(f.HealthBands) > 0 {
		w = append(w, "c.health_band = ANY("+b.Arg(f.HealthBands)+"::text[])")
	}
	if f.Q != "" {
		w = append(w, "c.name ILIKE "+b.Arg(likePrefix(f.Q))+" ESCAPE '\\'")
	}
	return w
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func likePrefix(q string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}
