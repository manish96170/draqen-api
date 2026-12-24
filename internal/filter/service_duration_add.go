package filter

import "time"

// Add returns t plus the duration in the time zone loc (nil means UTC), F07 4.4: months and years move the calendar date and clamp
// to the last day of the target month (Jan 31 + P1M = Feb 28/29, Feb 29 + P1Y = Feb 28), weeks and days keep the wall clock time of
// loc across DST changes, hours, minutes and seconds are exact elapsed time. The parts apply in that order (the docs do not name an
// order; java.time order Period then Duration is used). A negative duration subtracts every part.
func (d Duration) Add(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	sign := int64(1)
	if d.Neg {
		sign = -1
	}
	t = t.In(loc)
	if months := (d.Years*12 + d.Months) * sign; months != 0 {
		t = addMonths(t, months, loc)
	}
	if days := (d.Weeks*7 + d.Days) * sign; days != 0 {
		y, m, dd := t.Date()
		h, mi, s := t.Clock()
		t = time.Date(y, m, dd+int(days), h, mi, s, t.Nanosecond(), loc)
	}
	secs := (d.Hours*3600 + d.Minutes*60 + d.Seconds) * sign
	return time.Unix(t.Unix()+secs, int64(t.Nanosecond())).In(loc)
}

// addMonths moves t by n months keeping the day of month when the target month has it and the last day of the month otherwise.
func addMonths(t time.Time, n int64, loc *time.Location) time.Time {
	y, m, day := t.Date()
	h, mi, s := t.Clock()
	idx := int64(y)*12 + int64(m-1) + n
	ty, tm := int(idx/12), time.Month(idx%12+1)
	if idx < 0 && idx%12 != 0 {
		ty, tm = int(idx/12)-1, time.Month(idx%12+13)
	}
	if last := daysIn(ty, tm); day > last {
		day = last
	}
	return time.Date(ty, tm, day, h, mi, s, t.Nanosecond(), loc)
}

func daysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 12, 0, 0, 0, time.UTC).Day()
}
