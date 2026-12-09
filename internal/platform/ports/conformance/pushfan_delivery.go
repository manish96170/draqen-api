package conformance

import (
	"bytes"
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
)

func pushFanDelivery() []Case[PushFanSubject] {
	return []Case[PushFanSubject]{
		{Name: "provider caps and probe", Run: func(t T, s PushFanSubject) {
			probeAndCaps(t, s.Hub, pushfan.KnownFlags(), pushfan.KnownLimits())
		}},
		pfCase("delivers the event in publish order", func(x pfx) {
			c, _ := x.sub(x.ch)
			for i := 0; i < 5; i++ {
				x.pub(x.ch, pushfan.Event{ID: fmt.Sprint(i), Type: "t", Data: []byte{byte(i)}})
			}
			for i := 0; i < 5; i++ {
				ev, ok := x.recv(c)
				if !ok || ev.ID != fmt.Sprint(i) || ev.Type != "t" || !bytes.Equal(ev.Data, []byte{byte(i)}) {
					x.t.Fatalf("event %d: %+v open=%v", i, ev, ok)
				}
			}
		}, pushfan.CapPush),
		pfCase("channels are isolated and nothing is replayed", func(x pfx) {
			x.pub(x.ch, pushfan.Event{Type: "before"})
			a, _ := x.sub(x.ch)
			b, _ := x.sub(x.ch + "-other")
			x.pub(x.ch, pushfan.Event{Type: "t"})
			if ev, _ := x.recv(a); ev.Type != "t" {
				x.t.Errorf("got %+v, want the event published after subscribing", ev)
			}
			x.quiet(b)
		}, pushfan.CapPush),
		pfCase("every subscriber gets its own copy", func(x pfx) {
			a, _ := x.sub(x.ch)
			b, _ := x.sub(x.ch)
			data := []byte("abc")
			x.pub(x.ch, pushfan.Event{Type: "t", Data: data})
			data[0] = 'X'
			ea, _ := x.recv(a)
			if len(ea.Data) != 3 {
				x.t.Fatalf("data %q, want abc", ea.Data)
			}
			ea.Data[1] = 'Y'
			eb, _ := x.recv(b)
			if string(eb.Data) != "abc" {
				x.t.Errorf("subscribers share or alias data: %q", eb.Data)
			}
		}, pushfan.CapPush),
	}
}

func pushFanLifecycle() []Case[PushFanSubject] {
	return []Case[PushFanSubject]{
		pfCase("cancel closes the subscription", func(x pfx) {
			c, cancel := x.sub(x.ch)
			cancel()
			if _, ok := x.recv(c); ok {
				x.t.Errorf("event on a cancelled subscription")
			}
			x.pub(x.ch, pushfan.Event{Type: "t"})
		}, pushfan.CapPush),
		pfCase("max conns is enforced", func(x pfx) {
			n, ok := x.h.Caps().Limit(pushfan.CapMaxConns)
			if !ok || n > 100 {
				x.t.Skipf("no small max_conns limit is declared")
			}
			for i := int64(0); i < n; i++ {
				x.sub(x.ch)
			}
			_, err := x.h.Subscribe(bg(), x.ch)
			kindIs(x.t, err, ports.KindLimit)
		}, pushfan.CapPush),
	}
}
