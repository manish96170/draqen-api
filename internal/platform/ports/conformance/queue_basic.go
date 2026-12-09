package conformance

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func queueDeliveryCases() []Case[QueueSubject] {
	return append(append(queueSettleCases(), queueNackCases()...), queueBusyCases()...)
}

func queueSettleCases() []Case[QueueSubject] {
	return []Case[QueueSubject]{
		qCase("publish delivers the message intact", func(x qx) {
			ch := x.collect(1, nil)
			m := x.msg(`{"n":1}`)
			m.GroupKey = "g"
			x.pub(m)
			d := x.recv(ch)
			if d.Queue != x.s.Name || d.Kind != x.s.Kind || d.WorkspaceID != x.ws || d.GroupKey != "g" || !sameJSON(d.Payload, m.Payload) {
				x.t.Errorf("delivery differs from the message: %+v", d.Message)
			}
			if d.ID == "" || d.Attempt != 1 || d.ReceivedAt.IsZero() || d.Ack == nil || d.Nack == nil || d.Extend == nil {
				x.t.Errorf("delivery bookkeeping: id=%q attempt=%d", d.ID, d.Attempt)
			}
		}),
		qCase("an acknowledged message is not delivered again", func(x qx) {
			ch := x.collect(1, nil)
			x.pub(x.msg(`{}`))
			x.recv(ch)
			if x.s.Advance != nil {
				x.s.Advance(24 * time.Hour)
			}
			x.quiet(ch)
		}),
		qCase("an explicit ack inside the handler settles the message", func(x qx) {
			ch := x.collect(1, func(d queue.Delivery) error { noErr(x.t, d.Ack(), "ack"); return nil })
			x.pub(x.msg(`{}`))
			x.recv(ch)
			x.quiet(ch)
		}),
	}
}

func queueNackCases() []Case[QueueSubject] {
	return []Case[QueueSubject]{
		qCase("nack redelivers with the next attempt", func(x qx) {
			ch := x.collect(1, func(d queue.Delivery) error {
				if d.Attempt == 1 {
					noErr(x.t, d.Nack(0), "nack")
				}
				return nil
			})
			x.pub(x.msg(`{"k":"v"}`))
			x.recv(ch)
			d := x.recv(ch)
			if d.Attempt != 2 || !sameJSON(d.Payload, []byte(`{"k":"v"}`)) {
				x.t.Errorf("redelivery: attempt %d payload %s", d.Attempt, d.Payload)
			}
		}),
		qCase("a handler error is a nack that waits for its backoff", func(x qx) {
			ch := x.collect(1, func(d queue.Delivery) error {
				if d.Attempt == 1 {
					return errors.New("transient")
				}
				return nil
			})
			x.pub(x.msg(`{}`))
			x.recv(ch)
			x.quiet(ch)
			x.s.Advance(time.Hour)
			if d := x.recv(ch); d.Attempt != 2 {
				x.t.Errorf("attempt %d, want 2", d.Attempt)
			}
		}, QueueCapClock),
	}
}

func queueBusyCases() []Case[QueueSubject] {
	return []Case[QueueSubject]{
		qCase("each message of a busy queue goes to one subscriber once", func(x qx) {
			const total = 20
			var mu sync.Mutex
			seen := map[string]int{}
			ch := x.collect(4, func(d queue.Delivery) error { mu.Lock(); seen[d.ID]++; mu.Unlock(); return nil })
			for i := 0; i < total; i++ {
				x.pub(x.msg(`{}`))
			}
			for i := 0; i < total; i++ {
				x.recv(ch)
			}
			x.quiet(ch)
			mu.Lock()
			defer mu.Unlock()
			if len(seen) != total {
				x.t.Errorf("%d distinct deliveries, want %d", len(seen), total)
			}
		}),
		qCase("invalid messages and handlers are refused", func(x qx) {
			neg := x.msg(`{}`)
			neg.Delay = -1
			noQ, noKind := x.msg(`{}`), x.msg(`{}`)
			noQ.Queue, noKind.Kind = "", ""
			for _, m := range []queue.Message{noQ, noKind, neg} {
				if err := x.s.Queue.Publish(bg(), m); !errors.Is(err, queue.ErrBadMessage) {
					x.t.Errorf("publish of an invalid message (queue %q, kind %q, delay %s): got %v", m.Queue, m.Kind, m.Delay, err)
				}
			}
			if err := x.s.Queue.Subscribe(bg(), x.s.Name, nil, queue.SubOpts{}); !errors.Is(err, queue.ErrBadMessage) {
				x.t.Errorf("nil handler: got %v", err)
			}
		}),
	}
}
