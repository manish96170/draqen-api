package scheduler

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"
)

// TickTimeout is the per-tick wall budget (jobs-and-schedulers section 2: per-tick timeout 25 s).
const TickTimeout = 25 * time.Second

var (
	ErrUnknownTick = errors.New("scheduler: unknown tick")
	ErrBadTick     = errors.New("scheduler: invalid tick")
	ErrBadDue      = errors.New("scheduler: invalid due time")
	ErrNotBound    = errors.New("scheduler: no database bound")
	ErrNoTicks     = errors.New("scheduler: no tick registered")
)

type registry struct {
	mu    sync.RWMutex
	ticks map[string]Tick
}

var (
	reg  = &registry{ticks: map[string]Tick{}}
	name = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
)

// Register adds a tick. It panics on an invalid or duplicate tick, at boot, like http.Handle: a scheduler that silently drops a tick is
// worse than one that does not start.
func Register(t Tick) {
	if err := check(t); err != nil {
		panic(err)
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if _, dup := reg.ticks[t.Name]; dup {
		panic(fmt.Errorf("%w: %q registered twice", ErrBadTick, t.Name))
	}
	c := t
	reg.ticks[c.Name] = c
}

func check(t Tick) error {
	switch {
	case !name.MatchString(t.Name):
		return fmt.Errorf("%w: name %q", ErrBadTick, t.Name)
	case t.Cadence < time.Second:
		return fmt.Errorf("%w: %q cadence below 1s", ErrBadTick, t.Name)
	case t.Run == nil:
		return fmt.Errorf("%w: %q has no Run", ErrBadTick, t.Name)
	}
	return nil
}

func lookup(n string) (Tick, bool) {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	t, ok := reg.ticks[n]
	return t, ok
}

func all() []Tick {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	out := make([]Tick, 0, len(reg.ticks))
	for _, t := range reg.ticks {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
