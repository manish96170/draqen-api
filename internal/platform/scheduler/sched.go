package scheduler

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// TickTimeout is the per-tick wall budget (jobs-and-schedulers section 2: per-tick timeout 25 s).
const TickTimeout = 25 * time.Second

// replayHorizon is how old a delivered due time may be; it stays well inside the 60-day ledger retention (06 line 1439), so a purged slot
// can never be replayed.
const replayHorizon = 30 * 24 * time.Hour

var (
	ErrUnknownTick = errors.New("scheduler: unknown tick")
	ErrBadTick     = errors.New("scheduler: invalid tick")
	ErrBadDue      = errors.New("scheduler: invalid due time")
	ErrNotBound    = errors.New("scheduler: no database bound")
	ErrNoTicks     = errors.New("scheduler: no tick registered")
	ErrLeaderBusy  = errors.New("scheduler: another instance is leading the slot and has not committed")
	ErrBusy        = errors.New("scheduler: no leader capacity")
	ErrTickTimeout = errors.New("scheduler: tick exceeded its budget")
	ErrNoTx        = errors.New("scheduler: tick needs the leader transaction")
)

// Dotted lowercase names (system.daily, usage.rollover) are schedulable: the F27 6.4 schedule table lists them next to the tick-* names.
var tickName = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,62}$`)

type leadFunc func(ctx context.Context, t Tick, slot time.Time) (bool, error)

// Scheduler is the immutable wiring built once at start-up: the ticks, the database and the leader capacity. It holds no package state.
type Scheduler struct {
	q       db.DB
	ticks   map[string]Tick
	order   []Tick
	lead    leadFunc
	poll    time.Duration
	slots   chan struct{}
	gmu     sync.Mutex
	readyOK bool
	gate    func(context.Context, db.DB, bool) error
}

// New seals the ticks. An invalid or duplicate tick, no tick or no database is an error: a scheduler that silently drops a tick is worse
// than one that does not start. Leader capacity is bounded by the pool: a leader holds one connection and its tick may need a second.
func New(q db.DB, ts ...Tick) (*Scheduler, error) {
	if q == nil {
		return nil, ErrNotBound
	}
	if len(ts) == 0 {
		return nil, ErrNoTicks
	}
	s := &Scheduler{q: q, ticks: map[string]Tick{}, poll: time.Second}
	for _, t := range ts {
		if err := check(t); err != nil {
			return nil, err
		}
		if _, dup := s.ticks[t.Name]; dup {
			return nil, fmt.Errorf("%w: %q registered twice", ErrBadTick, t.Name)
		}
		s.ticks[t.Name] = t
		s.order = append(s.order, t)
	}
	sort.Slice(s.order, func(i, j int) bool { return s.order[i].Name < s.order[j].Name })
	s.slots = make(chan struct{}, leaders(q))
	s.lead, s.gate = s.leadSlot, Verify
	return s, nil
}

func check(t Tick) error {
	switch {
	case !tickName.MatchString(t.Name):
		return fmt.Errorf("%w: name %q", ErrBadTick, t.Name)
	case t.Cadence < time.Second:
		return fmt.Errorf("%w: %q cadence below 1s", ErrBadTick, t.Name)
	case t.Run == nil:
		return fmt.Errorf("%w: %q has no Run", ErrBadTick, t.Name)
	}
	return nil
}

func leaders(q db.DB) int {
	p := q.Prober()
	if p == nil {
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return max(1, int(p.Probe(ctx).PoolMax)/2)
}

// Has reports whether a tick of this name is registered.
func (s *Scheduler) Has(name string) bool { _, ok := s.ticks[name]; return ok }

// Handle is the Lambda scheduler entry. An unknown name, a zero due time, a due time more than one cadence ahead of the clock or older than
// the replay horizon is an error (never a silent skip); a slot that ran, or whose leader is another instance, returns nil.
func (s *Scheduler) Handle(ctx context.Context, name string, due time.Time) error {
	t, ok := s.ticks[name]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownTick, name)
	}
	now := clock.From(ctx).Now()
	if due.IsZero() || due.After(now.Add(t.Cadence)) || due.Before(now.Add(-replayHorizon)) {
		return fmt.Errorf("%w: %q", ErrBadDue, name)
	}
	if err := s.verified(ctx); err != nil {
		return err
	}
	_, err := s.lead(ctx, t, slotOf(t, due))
	return err
}

// Run is the container-mode ticker: one goroutine per tick, so a slow or failing tick never delays another. It returns when ctx ends.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.verified(ctx); err != nil {
		return err
	}
	var wg sync.WaitGroup
	for _, t := range s.order {
		wg.Add(1)
		go func() { defer wg.Done(); s.loop(ctx, t) }()
	}
	wg.Wait()
	return nil
}
