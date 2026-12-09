package conformance

import (
	"context"
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
)

func pushFanRules() []Case[PushFanSubject] {
	return []Case[PushFanSubject]{
		pfCase("publish without subscribers is not an error", func(x pfx) {
			x.pub(x.ch, pushfan.Event{Type: "t"})
		}, pushfan.CapPush),
		pfCase("invalid channels and events", func(x pfx) {
			for _, ch := range []string{"", strings.Repeat("c", pushfan.MaxChannelBytes+1), "a\nb", "a\x00b"} {
				kindIs(x.t, x.h.Publish(bg(), ch, pushfan.Event{Type: "t"}), ports.KindInvalid)
				_, err := x.h.Subscribe(bg(), ch)
				kindIs(x.t, err, ports.KindInvalid)
			}
			for _, ev := range []pushfan.Event{{}, {Type: "a\nb"}, {Type: "t", ID: "a\rb"}, {Type: "t", ID: "a\x00"}, {Type: "t", Data: make([]byte, pushfan.MaxEventBytes+1)}} {
				kindIs(x.t, x.h.Publish(bg(), x.ch, ev), ports.KindInvalid)
			}
		}, pushfan.CapPush),
		pfCase("cancelled context", func(x pfx) {
			ctx, cancel := context.WithCancel(bg())
			cancel()
			kindIs(x.t, x.h.Publish(ctx, x.ch, pushfan.Event{Type: "t"}), ports.KindTimeout)
			_, err := x.h.Subscribe(ctx, x.ch)
			kindIs(x.t, err, ports.KindTimeout)
		}, pushfan.CapPush),
		{Name: "transport off refuses publish and subscribe", Lacks: []ports.Cap{pushfan.CapPush}, Run: func(t T, s PushFanSubject) {
			kindIs(t, s.Hub.Publish(bg(), "conf", pushfan.Event{Type: "t"}), ports.KindUnsupported)
			_, err := s.Hub.Subscribe(bg(), "conf")
			kindIs(t, err, ports.KindUnsupported)
		}},
	}
}
