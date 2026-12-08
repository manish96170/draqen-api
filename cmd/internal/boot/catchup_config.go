package boot

import (
	"strconv"
	"strings"
)

const (
	envCatchUp    = "EVENTS_CATCHUP"
	envCatchUpMax = "EVENTS_CATCHUP_MAX"
	defaultSlots  = 2
)

// CatchUpConfig is the explicit switch of the events catch-up. Enabled is true only on an explicit true; Max sizes the one CatchUpLimiter of the
// pool.
type CatchUpConfig struct {
	Enabled bool
	Max     int
}

// parseCatchUp reads EVENTS_CATCHUP and EVENTS_CATCHUP_MAX for a worker. The limiter size must stay well below the database pool, because a hung
// handler holds a connection (B50-19): at most half of DB_POOL_MAX, default two (or the half when that is smaller). A size without the switch, a
// switch in Lambda (no loop runs between invocations) or a pool too small for a slot is refused rather than half applied.
func parseCatchUp(get func(string) string, poolMax int32, lambda bool) (CatchUpConfig, error) {
	raw, maxRaw := get(envCatchUp), get(envCatchUpMax)
	on := false
	if raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return CatchUpConfig{}, &SafeError{Class: "config", Msg: envCatchUp + " must be a boolean", Cause: err}
		}
		on = b
	}
	if !on {
		if maxRaw != "" {
			return CatchUpConfig{}, &SafeError{Class: "config", Msg: envCatchUpMax + " needs " + envCatchUp + "=true"}
		}
		return CatchUpConfig{}, nil
	}
	ceiling := int(poolMax) / 2
	switch {
	case lambda:
		return CatchUpConfig{}, &SafeError{Class: "config", Msg: envCatchUp + " needs the container worker loop; it is not available in Lambda"}
	case ceiling < 1:
		return CatchUpConfig{}, &SafeError{Class: "config", Msg: envCatchUp + " needs DB_POOL_MAX of at least 2"}
	}
	n := min(defaultSlots, ceiling)
	if maxRaw = strings.TrimSpace(maxRaw); maxRaw != "" {
		v, err := strconv.Atoi(maxRaw)
		if err != nil || v < 1 || v > ceiling {
			return CatchUpConfig{}, &SafeError{Class: "config", Msg: envCatchUpMax + " must be an integer from 1 to half of DB_POOL_MAX", Cause: err}
		}
		n = v
	}
	return CatchUpConfig{Enabled: true, Max: n}, nil
}
