package smart

import (
	"errors"
	"time"
)

const maxDurationPart = 100000

// duration is an ISO 8601 duration split into calendar parts and a fixed part.
type duration struct {
	years, months, days int
	fixed               time.Duration
}

func (d duration) addTo(t time.Time) time.Time {
	return t.AddDate(d.years, d.months, d.days).Add(d.fixed)
}

// prepDuration parses P[nY][nM][nW][nD][T[nH][nM][nS]]; each number is at most 100000 and at least one is present.
func prepDuration(a []Arg) (any, error) {
	if a[0].Kind != ArgString {
		return nil, errors.New("argument must be a string")
	}
	s := a[0].Str
	if len(s) < 2 || s[0] != 'P' {
		return nil, errors.New("duration must start with P")
	}
	var d duration
	inTime, seen := false, false
	used := map[string]bool{}
	for i := 1; i < len(s); {
		if s[i] == 'T' && !inTime {
			inTime, i = true, i+1
			continue
		}
		j, n := i, 0
		for ; j < len(s) && isDigit(s[j]); j++ {
			if n = n*10 + int(s[j]-'0'); n > maxDurationPart {
				return nil, errors.New("duration number too large")
			}
		}
		if j == i || j >= len(s) {
			return nil, errors.New("malformed duration")
		}
		key := string(s[j])
		if inTime {
			key = "T" + key
		}
		if used[key] || !d.set(s[j], n, inTime) {
			return nil, errors.New("unsupported duration designator")
		}
		used[key], seen, i = true, true, j+1
	}
	if !seen {
		return nil, errors.New("empty duration")
	}
	return d, nil
}

func (d *duration) set(unit byte, n int, inTime bool) bool {
	switch {
	case !inTime && unit == 'Y':
		d.years += n
	case !inTime && unit == 'M':
		d.months += n
	case !inTime && unit == 'W':
		d.days += 7 * n
	case !inTime && unit == 'D':
		d.days += n
	case inTime && unit == 'H':
		d.fixed += time.Duration(n) * time.Hour
	case inTime && unit == 'M':
		d.fixed += time.Duration(n) * time.Minute
	case inTime && unit == 'S':
		d.fixed += time.Duration(n) * time.Second
	default:
		return false
	}
	return true
}
