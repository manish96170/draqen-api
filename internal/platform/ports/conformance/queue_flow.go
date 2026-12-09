package conformance

import (
	"errors"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/queue"
)

func queueFlowCases() []Case[QueueSubject] {
	return append(queueGroupCases(), queueRetryCases()...)
}

func queueGroupCases() []Case[QueueSubject] {
	return []Case[QueueSubject]{
		groupOrderCase(),
		qCase("a dedupe key enqueues once per workspace", func(x qx) {
			ch := x.collectCtx(4, holdHandler) // the first delivery stays running, so the duplicate meets a live row
			other := ids.New()
			first := x.msg(`{}`)
			first.DedupeKey = "dk-1"
			x.pub(first)
			dup, third := first, first
			third.WorkspaceID = other
			x.pub(dup, third)
			got := map[[16]byte]bool{}
			for i := 0; i < 2; i++ {
				d := x.recv(ch)
				if d.DedupeKey != "dk-1" {
					x.t.Errorf("dedupe key %q", d.DedupeKey)
				}
				got[d.WorkspaceID] = true
			}
			x.quiet(ch)
			if !got[x.ws] || !got[other] {
				x.t.Errorf("deliveries reached workspaces %v", got)
			}
		}, QueueCapDedupe),
	}
}

func queueRetryCases() []Case[QueueSubject] {
	return []Case[QueueSubject]{
		qCase("a delayed message waits for the clock", func(x qx) {
			ch := x.collect(1, nil)
			m := x.msg(`{}`)
			m.Delay = 10 * time.Minute
			x.pub(m)
			x.quiet(ch)
			x.s.Advance(9 * time.Minute)
			x.quiet(ch)
			x.s.Advance(2 * time.Minute)
			x.recv(ch)
		}, QueueCapClock),
		qCase("a permanent error dead-letters without a retry", func(x qx) {
			ch := x.collect(1, func(queue.Delivery) error { return queue.Permanent(errors.New("poison")) })
			x.pub(x.msg(`{}`))
			x.recv(ch)
			x.waitDead(1)
			if x.s.Advance != nil {
				x.s.Advance(24 * time.Hour)
			}
			x.quiet(ch)
		}, QueueCapDeadLetter),
		qCase("attempts are bounded and the last nack dead-letters", func(x qx) {
			if x.s.MaxAttempts < 1 {
				x.t.Skipf("MaxAttempts is not declared")
			}
			ch := x.collect(1, func(d queue.Delivery) error { _ = d.Nack(0); return nil })
			x.pub(x.msg(`{}`))
			for i := 1; i <= x.s.MaxAttempts; i++ {
				if d := x.recv(ch); d.Attempt != i {
					x.t.Fatalf("delivery %d has attempt %d", i, d.Attempt)
				}
			}
			x.waitDead(1)
			x.quiet(ch)
		}, QueueCapDeadLetter),
	}
}

func groupOrderCase() Case[QueueSubject] {
	return qCase("a group key delivers one at a time in publish order", func(x qx) {
		const groups, per = 3, 5
		var mu sync.Mutex
		running, maxRun, finished := map[string]int{}, 0, 0
		order := map[string][]string{}
		ch := x.collect(4, func(d queue.Delivery) error {
			mu.Lock()
			running[d.GroupKey]++
			maxRun = max(maxRun, running[d.GroupKey])
			order[d.GroupKey] = append(order[d.GroupKey], string(d.Payload))
			mu.Unlock()
			time.Sleep(3 * time.Millisecond)
			mu.Lock()
			running[d.GroupKey]--
			finished++
			mu.Unlock()
			return nil
		})
		want := map[string][]string{}
		for i := 0; i < per; i++ {
			for _, g := range []string{"a", "b", "c"} {
				m := x.msg(`{"i":` + string(rune('0'+i)) + `}`)
				m.GroupKey = g
				want[g] = append(want[g], string(m.Payload))
				x.pub(m)
			}
		}
		for i := 0; i < groups*per; i++ {
			x.recv(ch)
		}
		// recv returns when a handler starts, not when it ends, so wait for every handler to record itself before reading the order.
		deadline := time.After(queueWait)
		for done := false; !done; {
			mu.Lock()
			done = finished == groups*per
			mu.Unlock()
			select {
			case <-deadline:
				done = true
			case <-time.After(time.Millisecond):
			}
		}
		mu.Lock()
		defer mu.Unlock()
		if maxRun != 1 {
			x.t.Errorf("a group ran %d deliveries at once", maxRun)
		}
		for g, w := range want {
			if len(order[g]) != len(w) {
				x.t.Fatalf("group %s: %d deliveries, want %d", g, len(order[g]), len(w))
			}
			for i := range w {
				if !sameJSON([]byte(order[g][i]), []byte(w[i])) {
					x.t.Errorf("group %s position %d: %s, want %s", g, i, order[g][i], w[i])
				}
			}
		}
	}, QueueCapOrdering)
}
