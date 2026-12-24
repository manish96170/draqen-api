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

const (
	maxDigits   = 10
	secPerMonth = 2629800 // 30.4375 days, so that 1200 months are exactly 100 Julian years
	capSeconds  = int64(MaxDurationYears) * 12 * secPerMonth
)

// ParseDuration accepts an ISO-8601 duration `[+-]P[nY][nM][nW][nD][T[nH][nM][nS]]` or a short form `[+-]<n>(m|h|d|w|mo|y)` (`m` is
// minutes, `mo` months). Anything else, an empty designator list, a trailing `T` and a span above 100 years return ErrBadDuration.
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
	if !ok || d.seconds() > capSeconds {
		return Duration{}, ErrBadDuration
	}
	return d, nil
}

func digits(s string) (n int64, rest string, ok bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i > maxDigits {
		return 0, s, false
	}
	n, _ = strconv.ParseInt(s[:i], 10, 64)
	return n, s[i:], true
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

// seconds is the span with calendar parts at their mean length, used only for the 100 year cap.
func (d Duration) seconds() int64 {
	return (d.Years*12+d.Months)*secPerMonth + d.Weeks*604800 + d.Days*86400 + d.Hours*3600 + d.Minutes*60 + d.Seconds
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
