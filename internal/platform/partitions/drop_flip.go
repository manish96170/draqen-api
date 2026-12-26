package partitions

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

func (d *Dropper) recordFlip(ctx context.Context, on bool, perr error, res *Result) error {
	val := map[bool]string{true: "on", false: "off"}[on]
	if perr != nil {
		val = "invalid"
	}
	return d.inTx(ctx, func(tx pgx.Tx) error {
		if err := exec(ctx, tx, jobLockSQL); err != nil {
			return err
		}
		now, err := d.dbNow(ctx, tx)
		if err != nil {
			return err
		}
		last, err := lastFlip(ctx, tx)
		if err != nil || last == val {
			return err
		}
		res.Notices = append(res.Notices, fmt.Sprintf("autodrop setting %q -> %q", last, val))
		if err = writeLog(ctx, tx, now, "toggle", EnvAutoDrop, map[string]any{"value": val, "previous": last}); err != nil || val != "on" || last == "" {
			return err
		}
		// off or invalid -> on: the 7 day window starts again, from a new notice
		res.Notices = append(res.Notices, "autodrop switched on: no drop before "+now.Add(AlertWindow).Format(time.RFC3339))
		return writeLog(ctx, tx, now, "first_notice", "environment", map[string]any{"reason": "switched_on", "drop_not_before": now.Add(AlertWindow)})
	})
}

// refuse records (once per subject and reason) that a table or partition is kept, and lists it in Result.Refused.
func (d *Dropper) refuse(ctx context.Context, tx pgx.Tx, now time.Time, parent, reason string, res *Result) error {
	if key := parent + ":" + reason; !slices.Contains(res.Refused, key) {
		res.Refused = append(res.Refused, key)
	}
	var seen bool
	if err := scanRow(ctx, tx, refusedSQL, []any{parent + ":" + reason}, &seen); err != nil || seen {
		return err
	}
	res.Notices = append(res.Notices, "refused "+parent+": "+reason)
	return writeLog(ctx, tx, now, "refused", parent+":"+reason, map[string]any{"table": parent, "reason": reason})
}
