package partitions

import (
	"context"
	"time"
)

// existingSQL looks a partition up by name and reads its bounds back from the catalog: the two timestamptz literals of pg_get_expr(relpartbound) carry their own
// offset, so the comparison does not depend on the session time zone. A DEFAULT, list or hash partition has no such literals and reads as a mismatch.
const existingSQL = `SELECT c.oid IS NOT NULL, coalesce(i.inhparent = to_regclass($2::text), false), b.m[1]::timestamptz, b.m[2]::timestamptz
  FROM (SELECT to_regclass($1::text) AS oid) r
  LEFT JOIN pg_class c ON c.oid = r.oid
  LEFT JOIN pg_inherits i ON i.inhrelid = c.oid
  LEFT JOIN LATERAL (SELECT regexp_match(pg_get_expr(c.relpartbound, c.oid), 'FROM \(''([^'']+)''\) TO \(''([^'']+)''\)') AS m) b ON true`

// exists reports whether the partition is already there. A relation of that name with other bounds, or that is not a partition of the table, is ErrBoundsMismatch.
func exists(ctx context.Context, q sender, t Table, sp Span) (bool, error) {
	var found, child bool
	var from, to *time.Time
	if err := scanRow(ctx, q, existingSQL, []any{"public." + sp.Name, "public." + t.Parent}, &found, &child, &from, &to); err != nil || !found {
		return false, err
	}
	if !child || from == nil || to == nil || !from.Equal(sp.From) || !to.Equal(sp.To) {
		return true, &Coded{Code: ErrBoundsMismatch.Code, Msg: sp.Name + " exists but is not the partition of " + t.Parent + " for " + sp.From.UTC().Format(time.RFC3339) + " to " + sp.To.UTC().Format(time.RFC3339)}
	}
	return true, nil
}
