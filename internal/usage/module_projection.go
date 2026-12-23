package usage

import "time"

// Projection is the linear extrapolation of RULE-14: used / elapsed_days * period_days. Shown is false before day 3 of the period or while less
// than 20 % of the limit is used (the numbers come from Config).
type Projection struct {
	Shown     bool
	Projected int64
	Exhausts  bool // projected usage exceeds the limit
}

// Project computes the projection for a counter. now is clamped into the period. Gauges and unlimited metrics are never projected.
func (e *Engine) Project(period, now time.Time, used, limit int64) Projection {
	if limit <= 0 || used <= 0 {
		return Projection{}
	}
	period = monthStart(period)
	periodDays := int64(period.AddDate(0, 1, 0).Sub(period) / (24 * time.Hour))
	elapsed := int64(now.UTC().Sub(period)/(24*time.Hour)) + 1 // day 1 is the first day
	if elapsed < int64(e.cfg.ProjectionAfterDays) || elapsed > periodDays {
		return Projection{}
	}
	if used*100 < limit*int64(e.cfg.ProjectionMinPercent) {
		return Projection{}
	}
	p := projected(used, elapsed, periodDays)
	return Projection{Shown: true, Projected: p, Exhausts: p > limit}
}

func projected(used, elapsed, periodDays int64) int64 {
	if used > (1<<63-1)/periodDays {
		return 1<<63 - 1
	}
	return used * periodDays / elapsed
}
