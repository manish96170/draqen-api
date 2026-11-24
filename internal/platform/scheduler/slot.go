package scheduler

import "time"

const week = 7 * 24 * time.Hour

// slotOf maps a due time to its cadence slot (UTC), so a redelivered or jittered due time names the same ledger row. Sub-day cadences
// align to the Unix epoch (midnight UTC for every divisor of a day), multi-week cadences to a UTC Sunday. Months, years and workspace-local
// times are not durations: they belong to the job_schedules driver (F27-I36). Leap seconds are not represented by Go time and are ignored.
func slotOf(t Tick, due time.Time) time.Time {
	d := due.UTC()
	if t.Cadence%week == 0 {
		anchor := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC) // a Sunday: weekly cadences count from it, not from the Unix epoch (a Thursday)
		return anchor.Add(d.Sub(anchor).Truncate(t.Cadence))
	}
	return d.Truncate(t.Cadence)
}
