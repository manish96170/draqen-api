package conformance

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/pushfan"
)

// PushFanSubject is what a pushfan factory returns.
type PushFanSubject struct{ Hub pushfan.Hub }

// RunPushFan runs the PushFan suite (portability.md 3.8) against the adapter the factory builds.
func RunPushFan(t *testing.T, f Factory[PushFanSubject]) {
	t.Helper()
	execute(tRunner{t}, f, func(s PushFanSubject) ports.Caps { return s.Hub.Caps() }, pushFanCases())
}

type pfx struct {
	t  T
	h  pushfan.Hub
	ch string
}

func pfCase(name string, fn func(x pfx), needs ...ports.Cap) Case[PushFanSubject] {
	return Case[PushFanSubject]{Name: name, Needs: needs, Run: func(t T, s PushFanSubject) {
		fn(pfx{t: t, h: s.Hub, ch: "conf-" + uniq()})
	}}
}

func (x pfx) sub(ch string) (<-chan pushfan.Event, context.CancelFunc) {
	x.t.Helper()
	ctx, cancel := context.WithCancel(bg())
	x.t.Cleanup(cancel)
	c, err := x.h.Subscribe(ctx, ch)
	noErr(x.t, err, "subscribe")
	return c, cancel
}

func (x pfx) pub(ch string, ev pushfan.Event) {
	x.t.Helper()
	noErr(x.t, x.h.Publish(bg(), ch, ev), "publish")
}

func (x pfx) recv(c <-chan pushfan.Event) (pushfan.Event, bool) {
	x.t.Helper()
	select {
	case ev, ok := <-c:
		return ev, ok
	case <-time.After(eventually):
		x.t.Fatalf("no event within %s", eventually)
		return pushfan.Event{}, false
	}
}

func (x pfx) quiet(c <-chan pushfan.Event) {
	x.t.Helper()
	select {
	case ev, ok := <-c:
		x.t.Errorf("unexpected delivery %+v open=%v", ev, ok)
	case <-time.After(50 * time.Millisecond):
	}
}

func pushFanCases() []Case[PushFanSubject] {
	return append(append(pushFanDelivery(), pushFanLifecycle()...), pushFanRules()...)
}
