package filter

import (
	"errors"
	"time"
)

// ErrBadDate is returned for a date value that is neither a calendar date, an RFC 3339 datetime nor a duration (code filter.bad_value).
var ErrBadDate = errors.New("filter.bad_value: not a date")

// RelCtx pins what a relative value resolves against, once per request (F07 4.4): Now (never read from the clock here) and TZ, the
// workspace time zone. A nil TZ is UTC.
type RelCtx struct {
	Now time.Time
	TZ  *time.Location
}

func (c RelCtx) loc() *time.Location {
	if c.TZ == nil {
		return time.UTC
	}
	return c.TZ
}

// DateValue is a date-ish AST value resolved against a RelCtx. Instant is the exact instant (for a timestamptz column the operand of
// lt/lte/gt/gte); Date is `YYYY-MM-DD` (for a date column: `date(instant in TZ)`); DayStart and DayEnd bound the whole TZ day
// [DayStart, DayEnd) that `eq` and `neq` use when Day is true (a date only or a relative value, not an RFC 3339 datetime).
type DateValue struct {
	Instant  time.Time
	Date     string
	DayStart time.Time
	DayEnd   time.Time
	Day      bool
	Relative bool
}

// ResolveDate resolves one date value: `YYYY-MM-DD`, an RFC 3339 datetime, an ISO-8601 duration or a short duration (`-2w`). The text
// sugar today, yesterday and tomorrow is parser-only (F07 4.4) and is rejected here. An unusable value is ErrBadDuration when it looks
// like a duration and ErrBadDate otherwise; never a silent default.
func ResolveDate(v string, c RelCtx) (DateValue, error) {
	loc := c.loc()
	if len(v) == 10 && v[4] == '-' {
		day, err := time.ParseInLocation(time.DateOnly, v, loc)
		if err != nil {
			return DateValue{}, ErrBadDate
		}
		return dayValue(day, loc, false, true), nil
	}
	if v != "" && (v[0] == 'P' || v[0] == '-' || v[0] == '+' || v[0] >= '0' && v[0] <= '9' && !isDatetime(v)) {
		d, err := ParseDuration(v)
		if err != nil {
			return DateValue{}, err
		}
		v := dayValue(d.Add(c.Now, loc), loc, true, true)
		if !inRange(v.Instant) || !inRange(v.DayStart) {
			return DateValue{}, ErrBadDuration
		}
		return v, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return DateValue{}, ErrBadDate
	}
	out := dayValue(t.In(loc), loc, false, false)
	out.Instant = t.UTC()
	return out, nil
}

// inRange is the one bound on a resolved relative value: the year (UTC and TZ) is in [1, 9999], which JSON (RFC 3339) and PostgreSQL
// timestamptz both accept. Validate and QL cap only the years part, so P9999999999D validates and is answered with filter.bad_duration
// here. DayEnd of 9999-12-31 is the first instant of year 10000: it is an exclusive bound for SQL and never serialised.
func inRange(t time.Time) bool {
	return t.UTC().Year() >= 1 && t.UTC().Year() <= 9999 && t.Year() >= 1 && t.Year() <= 9999
}

func isDatetime(v string) bool { return len(v) > 10 && v[4] == '-' }

// dayValue fills the day fields from t, an instant (or the start of a date) in loc; wholeDay marks an eq/neq operand that covers the day.
func dayValue(t time.Time, loc *time.Location, relative, wholeDay bool) DateValue {
	t = t.In(loc)
	y, m, d := t.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	end := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	return DateValue{Instant: t.UTC(), Date: start.Format(time.DateOnly), DayStart: start.UTC(), DayEnd: end.UTC(), Day: wholeDay, Relative: relative}
}
