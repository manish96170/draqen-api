package partitions

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

const childrenSQL = `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid WHERE i.inhparent = $1::regclass ORDER BY 1`

// healGrants gives every existing child of the table the grants its parent holds and the child lacks. A partition made before a migration added a grant to the
// parent (the creator copies the parent's ACL once, at creation) misses it; nothing is revoked. Normally it finds nothing and writes nothing, so it takes no
// lock beyond the table's advisory lock. It returns how many grants it applied.
func (c *Creator) healGrants(ctx context.Context, t Table) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, c.step())
	defer cancel()
	tx, err := c.DB.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err = exec(ctx, tx, "SET lock_timeout = "+lockMillis(c.lockTimeout())); err != nil {
		return 0, err
	}
	if err = exec(ctx, tx, lockSQL, t.Parent); err != nil {
		return 0, err
	}
	want, err := readGrants(ctx, tx, "public."+t.Parent)
	if err != nil {
		return 0, err
	}
	var kids []string
	if err = eachRow(ctx, tx, childrenSQL, []any{"public." + t.Parent}, func(r pgx.Rows) (e error) {
		var n string
		if e = r.Scan(&n); e == nil {
			kids = append(kids, n)
		}
		return e
	}); err != nil {
		return 0, err
	}
	applied := 0
	for _, kid := range kids {
		have, err := readGrants(ctx, tx, "public."+kid)
		if err != nil {
			return 0, err
		}
		seen := map[grant]bool{}
		for _, g := range have {
			seen[g] = true
		}
		for _, g := range want {
			if seen[g] {
				continue
			}
			if err = g.apply(ctx, tx, kid); err != nil {
				return 0, fmt.Errorf("partitions: %s: %w", kid, err)
			}
			applied++
		}
	}
	return applied, tx.Commit(ctx)
}
