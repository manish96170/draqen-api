package partitions

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// createPartition is the DDL of one partition inside the caller's transaction (which holds the table's advisory lock and has checked that the partition is
// missing): the partition, ENABLE and FORCE RLS, the grants of the parent and the registry row.
func createPartition(ctx context.Context, tx pgx.Tx, t Table, sp Span) (err error) {
	child, parent := pgx.Identifier{"public", sp.Name}, pgx.Identifier{"public", t.Parent}
	f, u := sp.From.UTC(), sp.To.UTC() // always UTC midnights; the DDL takes literals, so the bounds are written from integers
	if err = exec(ctx, tx, "CREATE TABLE "+child.Sanitize()+" PARTITION OF "+parent.Sanitize()+" FOR VALUES FROM ('"+strconv.Itoa(f.Year())+"-"+strconv.Itoa(int(f.Month()))+"-"+strconv.Itoa(f.Day())+
		" 00:00:00+00') TO ('"+strconv.Itoa(u.Year())+"-"+strconv.Itoa(int(u.Month()))+"-"+strconv.Itoa(u.Day())+" 00:00:00+00')"); err != nil {
		return err
	}
	if err = exec(ctx, tx, "ALTER TABLE "+child.Sanitize()+" ENABLE ROW LEVEL SECURITY"); err != nil {
		return err
	}
	if err = exec(ctx, tx, "ALTER TABLE "+child.Sanitize()+" FORCE ROW LEVEL SECURITY"); err != nil {
		return err
	}
	if err = copyGrants(ctx, tx, "public."+t.Parent, sp.Name); err != nil {
		return err
	}
	if err = exec(ctx, tx, registerSQL, sp.Name, t.Parent, string(t.Class), sp.From, sp.To); err != nil {
		return err
	}
	return nil
}
