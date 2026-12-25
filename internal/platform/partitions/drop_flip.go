package partitions

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func (d *Dropper) recordFlip(ctx context.Context, now time.Time, on bool, perr error, res *Result) error {
	val := map[bool]string{true: "on", false: "off"}[on]
	if perr != nil {
		val = "invalid"
	}
	return d.inTx(ctx, func(tx pgx.Tx) error {
		last, err := lastFlip(ctx, tx)
		if err != nil || last == val {
			return err
		}
		res.Notices = append(res.Notices, fmt.Sprintf("autodrop setting %q -> %q", last, val))
		return writeLog(ctx, tx, now, "toggle", EnvAutoDrop, map[string]any{"value": val, "previous": last})
	})
}

// refuse records (once per subject and reason) that a table or partition is kept, and lists it in Result.Refused.
func (d *Dropper) refuse(ctx context.Context, tx pgx.Tx, now time.Time, parent, reason string, res *Result) error {
	res.Refused = append(res.Refused, parent+":"+reason)
	var seen bool
	if err := scanRow(ctx, tx, refusedSQL, []any{parent + ":" + reason}, &seen); err != nil || seen {
		return err
	}
	res.Notices = append(res.Notices, "refused "+parent+": "+reason)
	return writeLog(ctx, tx, now, "refused", parent+":"+reason, map[string]any{"table": parent, "reason": reason})
}
