package events

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Round 1, finding 2: a request that arrives after the last allowed reread started is not cleared. Every read here is overtaken by a caller that found the lease
// taken (and a row that became eligible after the read); after the allowed rereads the request stays pending and CatchUpDue serves it.
func TestARequestThatArrivesAfterTheLastRereadStaysPending(t *testing.T) {
	w := newWorld(t)
	w.add(1, true)
	w.onRead = func(call int) {
		if call <= 1+maxReruns {
			w.add(call+1, true)
			if n, _ := w.catchUp(context.Background()); n != 0 {
				t.Error("the waiter must not read")
			}
		}
	}
	if _, err := w.catchUp(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := w.state()
	if w.effect(4) != 0 || !s.Due || s.Req <= s.Obs || s.Token != "" {
		t.Fatalf("the request that arrived after the last read must stay pending: effect %d, %+v", w.effect(4), s)
	}
	w.onRead = nil
	reads := len(w.froms)
	if n, err := w.d.CatchUpDue(context.Background(), 10); err != nil || n != 1 || w.effect(4) != 1 || w.state().Due || len(w.froms) != reads+1 {
		t.Fatalf("one read serves the pending request and no stale request makes another: %d %v %+v", n, err, w.state())
	}
}

// Round 1, finding 3: a handler that ignores its context cannot hang the call. The call returns by its deadline with the lease released and the back-off
// started; the abandoned pass writes nothing and feeds nothing more, and no goroutine outlives the handler.
func TestAHandlerThatIgnoresItsContextCannotHangTheCall(t *testing.T) {
	old := abandonGrace
	abandonGrace = 20 * time.Millisecond
	t.Cleanup(func() { abandonGrace = old })
	base := runtime.NumGoroutine()
	w := newWorld(t)
	w.addMany(1, 5, true)
	hung, hang := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.onFeed = func(uuid.UUID) error {
		once.Do(func() { close(hung); <-hang })
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	returned := make(chan error, 1)
	go func() { _, err := w.catchUp(ctx); returned <- err }()
	select {
	case err := <-returned:
		if !errors.Is(err, errAbandoned) {
			t.Fatalf("%v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the call is hung by its handler")
	}
	<-hung
	s := w.state()
	if s.Token != "" || s.NextAt != t0.Add(gapBackoff).UnixMicro() || !s.Due || w.m.get("consumer_catchup_abandoned_total") != 1 {
		t.Fatalf("%+v", s)
	}
	close(hang)
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > base && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if runtime.NumGoroutine() > base {
		t.Fatalf("a goroutine outlived the handler: %d > %d", runtime.NumGoroutine(), base)
	}
	if !reflect.DeepEqual(w.state(), s) || w.effect(2) != 0 || w.effect(5) != 0 {
		t.Fatalf("the abandoned pass must write and feed nothing more: %+v", w.state())
	}
}

// Round 1, finding 4: when deliveries stop, CatchUpDue finishes what is pending: a blocker that was relayed since, a failed pass, a first sight nobody served,
// a holder that died. It respects the back-off and the lease and runs nothing for a stream that is finished.
func TestWhenDeliveriesStopCatchUpDueFinishesTheWork(t *testing.T) {
	w := newWorld(t)
	w.add(1, false)
	w.addMany(2, 3, true)
	ctx := context.Background()
	w.d.hint(ctx, "q", w.ws, &PosHint{Position: pos(3), Prev: &PrevHint{Position: pos(2)}}) // the stream's first sight, nobody runs the signal
	if n, err := w.d.CatchUpDue(ctx, 10); err != nil || n != 1 || w.effect(2) != 1 || w.effect(1) != 0 {
		t.Fatalf("a first sight that was never served: %d %v", n, err)
	}
	w.mark(1) // no delivery, no hint from here on
	if n, _ := w.d.CatchUpDue(ctx, 10); n != 0 {
		t.Fatal("inside the back-off nothing runs")
	}
	w.clk.Advance(gapBackoff)
	if n, err := w.d.CatchUpDue(ctx, 10); err != nil || n != 1 || w.effect(1) != 1 || w.state().Tip != pos(3) || w.state().Due {
		t.Fatalf("%d %v %+v", n, err, w.state())
	}
	if n, _ := w.d.CatchUpDue(ctx, 10); n != 0 {
		t.Fatal("a finished stream is not run")
	}
	w.add(4, true)
	w.onPage = func(Position, int) error { return context.DeadlineExceeded }
	_, _ = w.catchUp(ctx)
	w.onPage = nil
	w.clk.Advance(gapBackoff)
	if n, err := w.d.CatchUpDue(ctx, 10); err != nil || n != 1 || w.effect(4) != 1 {
		t.Fatalf("a failed pass is retried without a delivery: %d %v", n, err)
	}
	w.add(5, true)
	if _, _, err := w.lease(ctx, w.key(), "dead", w.clk.Now(), true); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.d.CatchUpDue(ctx, 10); n != 0 {
		t.Fatal("a live lease keeps CatchUpDue out")
	}
	w.clk.Advance(leaseFor + time.Second)
	if n, err := w.d.CatchUpDue(ctx, 10); err != nil || n != 1 || w.effect(5) != 1 || w.state().Token != "" {
		t.Fatalf("a holder that died: %d %v %+v", n, err, w.state())
	}
}
