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
	if absShape(v) && len(v) == 10 && v[4] == '-' {
		day, err := time.ParseInLocation(time.DateOnly, v, loc)
		if err != nil {
			return DateValue{}, ErrBadDate
		}
		out, ok := dayValue(day, loc, false, true)
		if !ok {
			return DateValue{}, ErrBadDate
		}
		return out, nil
	}
	if !absShape(v) && v != "" && (v[0] == 'P' || v[0] == '-' || v[0] == '+' || v[0] >= '0' && v[0] <= '9') {
		d, err := ParseDuration(v)
		if err != nil {
			return DateValue{}, err
		}
		if !yearOK(c.Now.UTC()) || !yearOK(c.Now.In(loc)) {
			return DateValue{}, ErrBadDuration
		}
		v, ok := dayValue(d.Add(c.Now, loc), loc, true, true)
		if !ok {
			return DateValue{}, ErrBadDuration
		}
		return v, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return DateValue{}, ErrBadDate
	}
	out, ok := dayValue(t.In(loc), loc, false, false)
	if !ok {
		return DateValue{}, ErrBadDate
	}
	return out, nil
}

// yearOK is the bound on every emitted value: the year, in the zone of t, is in [1, 9999] (JSON/RFC 3339 and PostgreSQL timestamptz safe).
// Validate and QL cap only the years part, so P9999999999D validates and is answered with filter.bad_duration here.
func yearOK(t time.Time) bool { return t.Year() >= 1 && t.Year() <= 9999 }

// absShape classifies the value shape first: an absolute date or datetime starts with an optional sign, a run of digits of any length
// and a '-' then a digit (2026-12-24, 10000-01-01, -0001-01-01, 2026-12-24T10:00:00Z). A duration has a letter (P or a unit) after the
// first digit run, so the two shapes never overlap. An absolute-shaped value that is out of range is bad_value, never bad_duration.
func absShape(v string) bool {
	i := 0
	if i < len(v) && (v[i] == '-' || v[i] == '+') {
		i++
	}
	j := i
	for j < len(v) && v[j] >= '0' && v[j] <= '9' {
		j++
	}
	return j > i && j+1 < len(v) && v[j] == '-' && v[j+1] >= '0' && v[j+1] <= '9'
}

// dayValue fills the day fields from t, an instant (or the start of a date) in loc; wholeDay marks an eq/neq operand that covers the day.
// It is the one final gate: the instant (UTC and loc), the civil date and the day start must all have a year in [1, 9999], else ok is
// false. DayEnd may be the first instant of year 10000 (exclusive SQL bound, never serialised).
func dayValue(t time.Time, loc *time.Location, relative, wholeDay bool) (DateValue, bool) {
	t = t.In(loc)
	y, m, d := t.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	end := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	v := DateValue{Instant: t.UTC(), Date: start.Format(time.DateOnly), DayStart: start.UTC(), DayEnd: end.UTC(), Day: wholeDay, Relative: relative}
	ok := y >= 1 && y <= 9999 && yearOK(v.Instant) && yearOK(t) && yearOK(v.DayStart) && yearOK(start)
	return v, ok
}
