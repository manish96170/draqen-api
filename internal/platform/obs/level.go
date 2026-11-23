package obs

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// DefaultLevel is the documented finite default for an empty, unknown or out-of-range level (F27 12.1 "minimal (default)", F00 OBS_LEVEL default minimal).
const DefaultLevel = Minimal

// String returns the lower-case name used in instance_config observability.level and OBS_LEVEL (unapproved addition to the frozen Level).
func (l Level) String() string {
	switch l {
	case Minimal:
		return "minimal"
	case Standard:
		return "standard"
	case Full:
		return "full"
	}
	return fmt.Sprintf("level(%d)", int(l))
}

// ParseLevel accepts minimal, standard or full (any case, surrounding space ignored); anything else is an error, never a guess.
func ParseLevel(s string) (Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "minimal":
		return Minimal, nil
	case "standard":
		return Standard, nil
	case "full":
		return Full, nil
	}
	return DefaultLevel, fmt.Errorf("obs: unknown observability level %q", s)
}

// Valid reports whether l is one of the three closed levels.
func (l Level) Valid() bool { return l >= Minimal && l <= Full }

func (l Level) orDefault() Level {
	if l.Valid() {
		return l
	}
	return DefaultLevel
}

// StaticLevel returns a level function that always answers l (an invalid l answers DefaultLevel).
func StaticLevel(l Level) func() Level {
	l = l.orDefault()
	return func() Level { return l }
}

var global atomic.Pointer[Config]

// CurrentLevel is the level of the configured process (DefaultLevel before Configure).
func CurrentLevel() Level {
	if c := global.Load(); c != nil && c.Level != nil {
		return c.Level().orDefault()
	}
	return DefaultLevel
}
