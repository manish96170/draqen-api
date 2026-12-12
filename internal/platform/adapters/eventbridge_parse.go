package adapters

import (
	"fmt"
	"time"
)

func parseDue(s string) (time.Time, error) {
	due, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: due is not RFC 3339", ErrBadTickEvent)
	}
	return due.UTC(), nil
}

// ParseTick validates the legacy single shape: a name and a due time in RFC 3339 are both required (the scheduler never guesses a slot).
// A list is refused here, so a single-tick consumer (the migrate profile) can never be handed several ticks.
func ParseTick(e TickEvent) (string, time.Time, error) {
	if e.Tick == "" || len(e.Ticks) > 0 {
		return "", time.Time{}, fmt.Errorf("%w: exactly one tick is required", ErrBadTickEvent)
	}
	due, err := parseDue(e.Due)
	if err != nil {
		return "", time.Time{}, err
	}
	return e.Tick, due, nil
}

// ParseTicks validates either shape and returns the tick names (one for the legacy shape) and the shared due time.
func ParseTicks(e TickEvent) ([]string, time.Time, error) {
	if len(e.Ticks) == 0 {
		name, due, err := ParseTick(e)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("%w: neither a tick nor a non-empty ticks list", ErrBadTickEvent)
		}
		return []string{name}, due, nil
	}
	if e.Tick != "" {
		return nil, time.Time{}, fmt.Errorf("%w: tick and ticks together are ambiguous", ErrBadTickEvent)
	}
	if len(e.Ticks) > MaxTicksPerEvent {
		return nil, time.Time{}, fmt.Errorf("%w: more than %d ticks", ErrBadTickEvent, MaxTicksPerEvent)
	}
	seen := map[string]bool{}
	for _, n := range e.Ticks {
		if !tickNameRE.MatchString(n) {
			return nil, time.Time{}, fmt.Errorf("%w: a tick name is empty or malformed", ErrBadTickEvent)
		}
		if seen[n] {
			return nil, time.Time{}, fmt.Errorf("%w: duplicate tick %q", ErrBadTickEvent, n)
		}
		seen[n] = true
	}
	due, err := parseDue(e.Due)
	if err != nil {
		return nil, time.Time{}, err
	}
	return e.Ticks, due, nil
}
