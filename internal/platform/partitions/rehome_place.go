package partitions

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

const startsSQL = `SELECT DISTINCT date_trunc($1::text, %s AT TIME ZONE 'UTC') AT TIME ZONE 'UTC' AS s FROM rehome_rows ORDER BY 1`

// place creates the missing partitions for the rows in rehome_rows and inserts them straight into their partitions (not through the parent, whose own
// policies need a tenant context). FORCE is lifted on a partition for the insert only. The inserted count must equal n.
func (c *Creator) place(ctx context.Context, tx pgx.Tx, t Table, key, cols string, n int64, res *RehomeResult) error {
	var starts []time.Time
	err := eachRow(ctx, tx, fmt.Sprintf(startsSQL, key), []any{string(t.Period)}, func(r pgx.Rows) error {
		var s time.Time
		if err := r.Scan(&s); err != nil {
			return err
		}
		starts = append(starts, s.UTC())
		return nil
	})
	if err != nil {
		return err
	}
	if len(starts) > MaxRehomeSpans {
		return &Coded{Code: ErrRehomeTooWide.Code, Msg: fmt.Sprintf("%s: the rows need %d partitions (limit %d)", t.Parent, len(starts), MaxRehomeSpans)}
	}
	var moved int64
	for _, s := range starts {
		sp := Span{Name: t.Name(s), From: s, To: t.Next(s)}
		found, err := exists(ctx, tx, t, sp)
		if err != nil {
			return err
		}
		if !found {
			if err = createPartition(ctx, tx, t, sp); err != nil {
				return fmt.Errorf("partitions: %s: %w", sp.Name, err)
			}
			res.Created = append(res.Created, sp.Name)
		} else {
			res.Existing++
		}
		got, err := insertSpan(ctx, tx, sp, key, cols)
		if err != nil {
			return fmt.Errorf("partitions: %s: %w", sp.Name, err)
		}
		moved += got
	}
	if moved != n {
		return fmt.Errorf("partitions: %s: moved %d of %d rows", t.Parent, moved, n)
	}
	res.Moved = moved
	return nil
}

func insertSpan(ctx context.Context, tx pgx.Tx, sp Span, key, cols string) (int64, error) {
	child := pgx.Identifier{"public", sp.Name}.Sanitize()
	if err := exec(ctx, tx, "ALTER TABLE "+child+" NO FORCE ROW LEVEL SECURITY"); err != nil {
		return 0, err
	}
	got, err := execRows(ctx, tx, "INSERT INTO "+child+" ("+cols+") OVERRIDING SYSTEM VALUE SELECT "+cols+" FROM rehome_rows WHERE "+key+" >= $1 AND "+key+" < $2", sp.From, sp.To)
	if err != nil {
		return 0, err
	}
	return got, exec(ctx, tx, "ALTER TABLE "+child+" FORCE ROW LEVEL SECURITY")
}
