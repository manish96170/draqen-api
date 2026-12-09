package conformance

import (
	"context"
	"errors"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
)

func pfRuleMutations() map[string]pfMut {
	return map[string]pfMut{
		"off transport accepts calls": {ports.NewCaps(nil, nil), &mutHub{
			pub: func(*mutHub, context.Context, string, pushfan.Event) error { return nil },
			sub: func(*mutHub, context.Context, string) (<-chan pushfan.Event, error) {
				return make(chan pushfan.Event), nil
			},
		}, []string{"transport off refuses publish and subscribe"}},
		"invalid channel is renamed": {pushfan.DefaultCaps(), &mutHub{pub: func(m *mutHub, c context.Context, ch string, ev pushfan.Event) error {
			if pushfan.ValidateChannel(ch) != nil {
				ch = "fixed"
			}
			return m.hub.Publish(c, ch, ev)
		}}, []string{"invalid channels and events"}},
		"max conns ignored": {ports.NewCaps([]ports.Cap{pushfan.CapPush}, map[ports.Cap]int64{pushfan.CapMaxConns: 2}), &mutHub{
			sub: func(m *mutHub, c context.Context, ch string) (<-chan pushfan.Event, error) {
				out, err := m.hub.Subscribe(c, ch)
				if ports.KindOf(err) == ports.KindLimit {
					return make(chan pushfan.Event), nil
				}
				return out, err
			}}, []string{"max conns is enforced"}},
		"publish ignores the context": {pushfan.DefaultCaps(), &mutHub{pub: func(m *mutHub, _ context.Context, ch string, ev pushfan.Event) error {
			return m.hub.Publish(context.Background(), ch, ev)
		}}, []string{"cancelled context"}},
		"probe fails": {pushfan.DefaultCaps(), &mutHub{probe: func() error { return errors.New("down") }}, []string{"provider caps and probe"}},
	}
}
