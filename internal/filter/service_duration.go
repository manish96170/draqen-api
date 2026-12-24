package filter

import (
	"errors"
	"strconv"
	"strings"
)

// ErrBadDuration is returned for text that is not a duration or is longer than MaxDurationYears (code filter.bad_duration, F07 4.4).
var ErrBadDuration = errors.New("filter.bad_duration")

// Duration is a parsed relative value (F07 4.4): calendar parts (Years, Months, Weeks, Days) and an exact part (Hours, Minutes, Seconds).
// Neg flips the sign of every part. The parts are not normalised, so P14M stays 14 months.
type Duration struct {
	Years, Months, Weeks, Days, Hours, Minutes, Seconds int64
	Neg                                                 bool
}

// maxComponent bounds every part but years. Validate and the query language accept longer digit runs there (only the years part is
// capped, see YearsWithinCap), so a longer run saturates here instead of failing: 1e10 days or 1e10 hours is about 27 million
// years or 1.1 million years, which Add computes in int64 seconds without overflow or panic.
const maxComponent = int64(9999999999)

// YearsWithinCap is the one cap rule of F07 4.4 shared by validation, the query language and resolution: the years part is at most
// MaxDurationYears; months, weeks, days and the T part are not capped beyond maxComponent (the docs name no measure for a total span).
func YearsWithinCap(years int64) bool { return years >= 0 && years <= MaxDurationYears }

// ParseDuration accepts an ISO-8601 duration `[+-]P[nY][nM][nW][nD][T[nH][nM][nS]]` or a short form `[+-]<n>(m|h|d|w|mo|y)` (`m` is
// minutes, `mo` months). Anything else, an empty designator list, a trailing `T` and a years part above 100 return ErrBadDuration.
func ParseDuration(s string) (Duration, error) {
	var d Duration
	if s != "" && (s[0] == '+' || s[0] == '-') {
		d.Neg = s[0] == '-'
		s = s[1:]
	}
	var ok bool
	if strings.HasPrefix(s, "P") {
		ok = d.parseISO(s[1:])
	} else {
		ok = d.parseShort(s)
	}
	if !ok || !YearsWithinCap(d.Years) {
		return Duration{}, ErrBadDuration
	}
	return d, nil
}

func digits(s string) (n int64, rest string, ok bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		if n < maxComponent {
			n = min(n*10+int64(s[i]-'0'), maxComponent)
		}
		i++
	}
	return n, s[i:], i > 0
}

func (d *Duration) parseISO(s string) bool {
	date, clock, hasT := strings.Cut(s, "T")
	if date == "" && !hasT || hasT && clock == "" {
		return false
	}
	return parseParts(date, "YMWD", []*int64{&d.Years, &d.Months, &d.Weeks, &d.Days}) &&
		parseParts(clock, "HMS", []*int64{&d.Hours, &d.Minutes, &d.Seconds})
}

// parseParts reads `<n><designator>` pairs in the order of designators; each may appear once.
func parseParts(s, designators string, dst []*int64) bool {
	next := 0
	for s != "" {
		n, rest, ok := digits(s)
		if !ok || rest == "" {
			return false
		}
		i := strings.IndexByte(designators[next:], rest[0])
		if i < 0 {
			return false
		}
		*dst[next+i] = n
		next += i + 1
		s = rest[1:]
	}
	return true
}

func (d *Duration) parseShort(s string) bool {
	n, rest, ok := digits(s)
	if !ok {
		return false
	}
	switch rest {
	case "y":
		d.Years = n
	case "mo":
		d.Months = n
	case "w":
		d.Weeks = n
	case "d":
		d.Days = n
	case "h":
		d.Hours = n
	case "m":
		d.Minutes = n
	default:
		return false
	}
	return true
}

// seconds is the span with calendar parts at their mean length (30.4375 day months); at most about 1e18 and only used for IsZero.
func (d Duration) seconds() int64 {
	return (d.Years*12+d.Months)*2629800 + d.Weeks*604800 + d.Days*86400 + d.Hours*3600 + d.Minutes*60 + d.Seconds
}

// IsZero reports P0D (and any all-zero duration).
func (d Duration) IsZero() bool { return d.seconds() == 0 }

// String is the canonical ISO form (`-P2W`, `P0D` for zero), the form the printer stores (F07 4.4).
func (d Duration) String() string {
	if d.IsZero() {
		return "P0D"
	}
	var b strings.Builder
	if d.Neg {
		b.WriteByte('-')
	}
	b.WriteByte('P')
	part := func(n int64, u byte) {
		if n != 0 {
			b.WriteString(strconv.FormatInt(n, 10))
			b.WriteByte(u)
		}
	}
	part(d.Years, 'Y')
	part(d.Months, 'M')
	part(d.Weeks, 'W')
	part(d.Days, 'D')
	if d.Hours != 0 || d.Minutes != 0 || d.Seconds != 0 {
		b.WriteByte('T')
		part(d.Hours, 'H')
		part(d.Minutes, 'M')
		part(d.Seconds, 'S')
	}
	return b.String()
}
