package customers

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// apply evaluates the locked rows, saves them with one set-based statement and stages customer.health_changed for every ESTABLISHED band that moved (a
// first computation and a null score emit nothing). health_revision is bumped by the same statement, so the event key (customer:revision) is unique per
// crossing even though customers.version does not move.
func (j HealthJob) apply(ctx context.Context, tx db.Tx, ws uuid.UUID, cfg HealthConfig, rows []HealthRow, sig map[uuid.UUID]*HealthInputs, now time.Time) (batchOut, error) {
	var o batchOut
	recs := make([]healthRecord, 0, len(rows))
	type crossing struct {
		row      HealthRow
		res      HealthResult
		prev     int
		score    int
		band     string
		snapshot json.RawMessage
	}
	var cross []crossing
	for _, r := range rows {
		in := HealthInputs{}
		if s := sig[r.ID]; s != nil {
			in = *s
		}
		res := Evaluate(cfg, in)
		snap := buildSnapshot(res, cfg.WindowDays, now)
		rec := healthRecord{ID: r.ID, Score: res.Score, Signals: snap}
		prevBand := ""
		if r.Band != nil {
			prevBand = *r.Band
		}
		if res.Score != nil {
			b := HealthBand(*res.Score, prevBand, cfg.Bands)
			rec.Band = &b
			// ONE decision for both: the revision moves if and only if the event is staged (a stored band with a NULL score stages none)
			if rec.Crossed = IsCrossing(prevBand, res.Score, b) && r.Score != nil; rec.Crossed {
				cross = append(cross, crossing{r, res, *r.Score, *res.Score, b, snap})
			}
		}
		recs = append(recs, rec)
	}
	n, err := saveHealth(ctx, tx, ws, recs, now)
	if err != nil {
		return o, err
	}
	o.written, o.crossed = n, len(cross)
	for _, c := range cross {
		cust := Customer{ID: c.row.ID, WorkspaceID: ws, Slug: c.row.Slug, Version: c.row.Version}
		ev := EventHealthChanged(cust, c.row.Revision+1, c.score, c.prev, c.band, c.snapshot, cfg.WindowDays, nil, c.res.Missing)
		if err := emitAll(ctx, tx, []events.Event{ev}); err != nil {
			return o, err
		}
		if j.Notifier != nil && c.row.OwnerID != nil && *c.row.OwnerID != uuid.Nil {
			if err := j.Notifier.BandChanged(ctx, tx, ws, c.row.ID, *c.row.OwnerID, derefStr(c.row.Band), c.band, ev.IdempotencyKey); err != nil {
				return o, err
			}
		}
	}
	return o, nil
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
