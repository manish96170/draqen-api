package customers

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

// FlipRow is one issue of a customer with its org-shape visibility under two sides of a settings change.
type FlipRow struct {
	ID                        uuid.UUID
	Before, After             bool
	HiddenBefore, HiddenAfter bool
}

// Flipped reports whether the issue gained or lost the customer's view.
func (r FlipRow) Flipped() bool { return r.Before != r.After }

func hiddenSQL(b *sqlb.Builder, s VisSide) string {
	if s.HideLabel == nil {
		return "false"
	}
	return "(" + strings.ReplaceAll(sqlHidden, "%s", b.Arg(*s.HideLabel)) + ")"
}

// FlipPage reads the next issues of one customer after the cursor (ascending id, at most limit) with their visibility under from and to. It returns every
// row it scanned, so the caller advances the keyset from the last one. Issues under a security level are never read (the job holds no elevated grant, and a
// flag computed without the level check could disclose): they get no tombstone, which understates and never discloses. Deleted issues are skipped.
func (PgStore) FlipPage(ctx context.Context, q db.Querier, ws, customer, after uuid.UUID, limit int, from, to VisSide) ([]FlipRow, error) {
	stmt, args := sqlb.Bind(frag(func(b *sqlb.Builder) string {
		return "-- visibility:exempt system job: org-shape visibility flags of one customer's issues, no content; security-level issues are excluded\n" +
			"SELECT i.id, " + sideSQL(b, from) + ", " + sideSQL(b, to) + ", " + hiddenSQL(b, from) + ", " + hiddenSQL(b, to) +
			" FROM issues i WHERE i.workspace_id = " + b.Arg(ws) + " AND i.customer_id = " + b.Arg(customer) +
			" AND i.deleted_at IS NULL AND i.security_level_id IS NULL AND i.id > " + b.Arg(after) + " ORDER BY i.id LIMIT " + strconv.Itoa(limit)
	}), 1)
	rows, err := q.Query(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlipRow
	for rows.Next() {
		var r FlipRow
		if err = rows.Scan(&r.ID, &r.Before, &r.After, &r.HiddenBefore, &r.HiddenAfter); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (PgStore) CountRestricted(ctx context.Context, q db.Querier, ws, customer uuid.UUID) (int, error) {
	return one(ctx, q, 0, `-- visibility:exempt count of security-level issues of one customer, no content
SELECT count(*) FROM issues i WHERE i.workspace_id = $1 AND i.customer_id = $2 AND i.deleted_at IS NULL AND i.security_level_id IS NOT NULL`, ws, customer)
}
