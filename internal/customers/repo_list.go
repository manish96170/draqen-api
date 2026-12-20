package customers

import (
	"context"
	"strings"

	"github.com/google/uuid"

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
	if comp.DenyAll {
		return nil, nil, forbidden()
	}
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string { return listSQL(b, comp.Where, in) }), 1)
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

// Count is the total of the same filter without the cursor.
func (PgStore) Count(ctx context.Context, q db.Querier, vis visibility.Composer, actor reqctx.Actor, in ListSpec) (int, error) {
	comp, err := vis.Compose(ctx, q, visibility.Request{Actor: actor, Atom: AtomRead, Entity: "customer", Alias: "c", Mode: visibility.Count})
	if err != nil {
		return 0, err
	}
	if comp.DenyAll {
		return 0, forbidden()
	}
	in.After = nil
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "SELECT count(*) FROM customers c WHERE " + strings.Join(append([]string{comp.Where.Write(b)}, listFilters(b, in)...), " AND ")
	}), 1)
	var n int
	return n, q.QueryRow(ctx, stmt, args...).Scan(&n)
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
