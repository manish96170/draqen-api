package scheduler

import "time"

const week = 7 * 24 * time.Hour

// skew is the clock tolerance at a slot boundary: a due or local time up to skew before a boundary names the slot that starts there, so
// instances whose clocks differ by a second or two, and an on-time delivery with jitter, name one ledger row. Two genuinely adjacent
// scheduled dues are a whole cadence apart and stay distinct.
const skew = 2 * time.Second

// slotOf maps a due time to its cadence slot (UTC). Sub-day cadences
// align to the Unix epoch (midnight UTC for every divisor of a day), multi-week cadences to a UTC Sunday. The slot is a ledger identity, not a schedule phase (a weekly slot starts Sunday 00:00 UTC; Sunday 04:00 is the job_schedules driver's). Months, years and workspace-local
// times are not durations: they belong to the job_schedules driver (F27-I36). Leap seconds are not represented by Go time and are ignored.
func slotOf(t Tick, due time.Time) time.Time {
	d := due.UTC().Add(min(skew, t.Cadence/4))
	if t.Cadence%week == 0 {
		anchor := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC) // a Sunday: weekly cadences count from it, not from the Unix epoch (a Thursday)
		return anchor.Add(d.Sub(anchor).Truncate(t.Cadence))
	}
	return d.Truncate(t.Cadence)
}
