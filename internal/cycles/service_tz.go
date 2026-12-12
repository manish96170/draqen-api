package cycles

import "time"

// LocalMidnight is the first instant of the local calendar day of t in loc (RULE-2). On a day whose midnight does not exist (a DST gap at
// 00:00, as in America/Sao_Paulo before 2019) it is the first instant that day, 01:00 local.
func LocalMidnight(loc *time.Location, t time.Time) time.Time {
	l := t.In(loc)
	return dayStart(loc, l.Year(), l.Month(), l.Day())
}

// AddLocalDays is the local midnight n calendar days after the local day of t. It counts calendar days, not 24-hour blocks, so across a DST change
// the result is still a local midnight (the span is 23 or 25 hours longer or shorter than n*24h).
func AddLocalDays(loc *time.Location, t time.Time, n int) time.Time {
	l := t.In(loc)
	return dayStart(loc, l.Year(), l.Month(), l.Day()+n)
}

func dayStart(loc *time.Location, y int, m time.Month, d int) time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	want := time.Date(y, m, d, 12, 0, 0, 0, time.UTC)
	if t.Year() != want.Year() || t.Month() != want.Month() || t.Day() != want.Day() {
		t = t.Add(time.Hour)
	}
	return t.UTC()
}
