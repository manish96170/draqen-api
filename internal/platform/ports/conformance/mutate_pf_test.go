package conformance

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
)

type hub = pushfan.Hub

// mutHub wraps a good hub and replaces one behaviour.
type mutHub struct {
	hub
	mu    sync.Mutex
	pub   func(m *mutHub, c context.Context, ch string, ev pushfan.Event) error
	sub   func(m *mutHub, c context.Context, ch string) (<-chan pushfan.Event, error)
	probe func() error
	state map[string]pushfan.Event
}

func (m *mutHub) Publish(c context.Context, ch string, ev pushfan.Event) error {
	if m.pub != nil {
		return m.pub(m, c, ch, ev)
	}
	return m.hub.Publish(c, ch, ev)
}

func (m *mutHub) Subscribe(c context.Context, ch string) (<-chan pushfan.Event, error) {
	if m.sub != nil {
		return m.sub(m, c, ch)
	}
	return m.hub.Subscribe(c, ch)
}

func (m *mutHub) Probe(c context.Context) error {
	if m.probe != nil {
		return m.probe()
	}
	return m.hub.Probe(c)
}

// forward copies events to a channel that the wrapper never closes.
func forward(c context.Context, in <-chan pushfan.Event, fix func(pushfan.Event) pushfan.Event) <-chan pushfan.Event {
	out := make(chan pushfan.Event, 16)
	go func() {
		for ev := range in {
			out <- fix(ev)
		}
		<-c.Done()
	}()
	return out
}

type pfMut struct {
	caps ports.Caps
	m    *mutHub
	want []string
}

func pfDeliveryMutations() map[string]pfMut {
	var held *pushfan.Event
	shared := map[string][]byte{}
	return map[string]pfMut{
		"publish leaks to a neighbour channel": {pushfan.DefaultCaps(), &mutHub{pub: func(m *mutHub, c context.Context, ch string, ev pushfan.Event) error {
			_ = m.hub.Publish(c, ch+"-other", ev)
			return m.hub.Publish(c, ch, ev)
		}}, []string{"channels are isolated and nothing is replayed"}},
		"events swap order": {pushfan.DefaultCaps(), &mutHub{pub: func(m *mutHub, c context.Context, ch string, ev pushfan.Event) error {
			if held == nil {
				held = &ev
				return nil
			}
			h := *held
			held = nil
			_ = m.hub.Publish(c, ch, ev)
			return m.hub.Publish(c, ch, h)
		}}, []string{"delivers the event in publish order"}},
		"last event is replayed": {pushfan.DefaultCaps(), &mutHub{state: map[string]pushfan.Event{},
			pub: func(m *mutHub, c context.Context, ch string, ev pushfan.Event) error {
				m.mu.Lock()
				m.state[ch] = ev
				m.mu.Unlock()
				return m.hub.Publish(c, ch, ev)
			},
			sub: func(m *mutHub, c context.Context, ch string) (<-chan pushfan.Event, error) {
				out, err := m.hub.Subscribe(c, ch)
				m.mu.Lock()
				last, ok := m.state[ch]
				m.mu.Unlock()
				if ok {
					_ = m.hub.Publish(c, ch, last)
				}
				return out, err
			}}, []string{"channels are isolated and nothing is replayed"}},
		"subscribers share the data": {pushfan.DefaultCaps(), &mutHub{sub: func(m *mutHub, c context.Context, ch string) (<-chan pushfan.Event, error) {
			in, err := m.hub.Subscribe(c, ch)
			return forward(c, in, func(ev pushfan.Event) pushfan.Event {
				m.mu.Lock()
				defer m.mu.Unlock()
				if d, ok := shared[ev.Type]; ok {
					ev.Data = d
				} else {
					shared[ev.Type] = ev.Data
				}
				return ev
			}), err
		}}, []string{"every subscriber gets its own copy"}},
		"cancel leaves the channel open": {pushfan.DefaultCaps(), &mutHub{sub: func(m *mutHub, c context.Context, ch string) (<-chan pushfan.Event, error) {
			in, err := m.hub.Subscribe(c, ch)
			return forward(c, in, func(ev pushfan.Event) pushfan.Event { return ev }), err
		}}, []string{"cancel closes the subscription"}},
	}
}

func TestMutationPushFan(t *testing.T) {
	defer func(d time.Duration) { eventually = d }(eventually)
	eventually = 200 * time.Millisecond
	cases := pfDeliveryMutations()
	for k, v := range pfRuleMutations() {
		cases[k] = v
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rr := newRecRunner(t)
			execute[PushFanSubject](rr, func(t T) PushFanSubject {
				f, err := pushfan.NewFake(tc.caps, 8)
				if err != nil {
					t.Fatalf("%v", err)
				}
				m := tc.m
				m.hub = f
				return PushFanSubject{Hub: m}
			}, func(s PushFanSubject) ports.Caps { return s.Hub.Caps() }, pushFanCases())
			rr.mustFail(tc.want...)
		})
	}
}
