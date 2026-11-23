package pushfan

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

// Fake is a goroutine-safe in-memory Hub. Each subscriber has a buffer of the size given to NewFake; a full buffer drops the subscriber
// (channel closed, counted by Dropped). Delivery order per subscriber is publish order.
type Fake struct {
	mu       sync.Mutex
	caps     ports.Caps
	buf      int
	subs     map[string]map[*sub]struct{}
	live     int
	dropped  int
	probeErr error
}

type sub struct {
	ch   chan Event
	done chan struct{}
}

var _ Hub = (*Fake)(nil)

// DefaultCaps enables push with no connection limit declared.
func DefaultCaps() ports.Caps { return ports.NewCaps([]ports.Cap{CapPush}, nil) }

// NewFake returns a Fake with the given caps (validated against KnownCaps) and a per-subscriber buffer >= 1.
func NewFake(caps ports.Caps, buffer int) (*Fake, error) {
	if buffer < 1 {
		return nil, ports.Invalid("pushfan", "NewFake", "buffer must be >= 1")
	}
	if err := caps.Validate(KnownFlags(), KnownLimits()); err != nil {
		return nil, err
	}
	return &Fake{caps: caps.Clone(), buf: buffer, subs: map[string]map[*sub]struct{}{}}, nil
}

func (*Fake) Provider() string { return "fake" }

func (f *Fake) Caps() ports.Caps { return f.caps.Clone() }

func (f *Fake) Probe(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ports.Sanitize("pushfan", "Probe", f.probeErr)
}

// SetProbeError makes Probe return err (nil clears it).
func (f *Fake) SetProbeError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeErr = err
}

// Dropped counts subscribers dropped for being slow.
func (f *Fake) Dropped() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dropped
}

func (f *Fake) remove(ch string, s *sub) {
	if _, ok := f.subs[ch][s]; ok {
		delete(f.subs[ch], s)
		close(s.ch)
		close(s.done)
		f.live--
	}
}

func (f *Fake) Publish(ctx context.Context, channel string, ev Event) error {
	if err := f.guard(ctx, "Publish", channel); err != nil {
		return err
	}
	if err := ValidateEvent(ev); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.subs[channel] {
		select {
		case s.ch <- Event{ID: ev.ID, Type: ev.Type, Data: append([]byte(nil), ev.Data...)}:
		default:
			f.remove(channel, s)
			f.dropped++
		}
	}
	return nil
}

func (f *Fake) guard(ctx context.Context, op, channel string) error {
	if err := ctx.Err(); err != nil {
		return &ports.Error{Kind: ports.KindTimeout, Port: "pushfan", Op: op, Cause: err}
	}
	if err := f.caps.Require("pushfan", op, CapPush); err != nil {
		return err
	}
	return ValidateChannel(channel)
}

func (f *Fake) Subscribe(ctx context.Context, channel string) (<-chan Event, error) {
	if err := f.guard(ctx, "Subscribe", channel); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if max, ok := f.caps.Limit(CapMaxConns); ok && int64(f.live) >= max {
		return nil, &ports.Error{Kind: ports.KindLimit, Port: "pushfan", Op: "Subscribe", Detail: "max_conns"}
	}
	s := &sub{ch: make(chan Event, f.buf), done: make(chan struct{})}
	if f.subs[channel] == nil {
		f.subs[channel] = map[*sub]struct{}{}
	}
	f.subs[channel][s] = struct{}{}
	f.live++
	go func() {
		select {
		case <-ctx.Done():
		case <-s.done:
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.remove(channel, s)
	}()
	return s.ch, nil
}
