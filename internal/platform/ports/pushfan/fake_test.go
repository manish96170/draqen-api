package pushfan

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func newFake(t *testing.T, caps ports.Caps, buf int) *Fake {
	t.Helper()
	f, err := NewFake(caps, buf)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestKnownCapsMatchSpec(t *testing.T) {
	var got []string
	for _, c := range KnownCaps() {
		got = append(got, string(c))
	}
	if strings.Join(got, " ") != "push max_conns bidirectional" {
		t.Fatalf("got %v", got)
	}
	if _, err := NewFake(ports.NewCaps([]ports.Cap{"typo"}, nil), 1); !errors.Is(err, ports.ErrInvalid) {
		t.Fatal("unknown cap accepted")
	}
	if _, err := NewFake(DefaultCaps(), 0); err == nil {
		t.Fatal("zero buffer accepted")
	}
}

func TestFanOutDeliversCopiesInOrderToEachSubscriber(t *testing.T) {
	f := newFake(t, DefaultCaps(), 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _ := f.Subscribe(ctx, "ws:1")
	b, _ := f.Subscribe(ctx, "ws:1")
	other, _ := f.Subscribe(ctx, "ws:2")
	data := []byte("x")
	for _, id := range []string{"1", "2"} {
		if err := f.Publish(ctx, "ws:1", Event{ID: id, Type: "issue.updated", Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	data[0] = 'Y'
	for _, ch := range []<-chan Event{a, b} {
		e1, e2 := <-ch, <-ch
		if e1.ID != "1" || e2.ID != "2" || string(e1.Data) != "x" {
			t.Fatalf("got %+v %+v", e1, e2)
		}
	}
	select {
	case e := <-other:
		t.Fatalf("other channel got %+v", e)
	default:
	}
	if err := f.Publish(ctx, "nobody", Event{Type: "t"}); err != nil {
		t.Fatalf("zero subscribers is not an error: %v", err)
	}
}

func TestSlowConsumerIsDroppedWithoutBlockingPublish(t *testing.T) {
	f := newFake(t, DefaultCaps(), 2)
	ctx := context.Background()
	slow, _ := f.Subscribe(ctx, "c")
	fast, _ := f.Subscribe(ctx, "c")
	done := make(chan struct{})
	go func() {
		for i := 0; i < 5; i++ {
			_ = f.Publish(ctx, "c", Event{Type: "t"})
			<-fast
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish blocked on a slow consumer")
	}
	n := 0
	for range slow {
		n++
	}
	if n != 2 || f.Dropped() != 1 {
		t.Fatalf("slow got %d buffered events, dropped=%d", n, f.Dropped())
	}
}

func TestContextEndClosesChannelAndFreesConnSlot(t *testing.T) {
	f := newFake(t, ports.NewCaps([]ports.Cap{CapPush}, map[ports.Cap]int64{CapMaxConns: 1}), 1)
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := f.Subscribe(ctx, "c")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Subscribe(context.Background(), "c"); !errors.Is(err, ports.ErrLimit) {
		t.Fatalf("over max_conns: %v", err)
	}
	cancel()
	if _, ok := <-ch; ok {
		t.Fatal("channel must close")
	}
	for i := 0; ; i++ {
		if _, err := f.Subscribe(context.Background(), "c"); err == nil {
			break
		}
		if i > 100 {
			t.Fatal("slot never freed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOffTransportAndStrictInput(t *testing.T) {
	off := newFake(t, ports.NewCaps(nil, nil), 1)
	ctx := context.Background()
	_, subErr := off.Subscribe(ctx, "c")
	if pubErr := off.Publish(ctx, "c", Event{Type: "t"}); !errors.Is(pubErr, ports.ErrUnsupported) || !errors.Is(subErr, ports.ErrUnsupported) {
		t.Fatalf("off transport: %v %v", pubErr, subErr)
	}
	f := newFake(t, DefaultCaps(), 1)
	for _, ev := range []Event{{}, {Type: "a\nb"}, {Type: "t", ID: "x\r"}, {Type: "t", Data: make([]byte, MaxEventBytes+1)}} {
		if err := f.Publish(ctx, "c", ev); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("%+v accepted", ev)
		}
	}
	for _, ch := range []string{"", "a\nb", strings.Repeat("a", MaxChannelBytes+1)} {
		if _, err := f.Subscribe(ctx, ch); !errors.Is(err, ports.ErrInvalid) {
			t.Errorf("channel %q accepted", ch)
		}
	}
}

func TestConcurrentPublishSubscribeIsRaceFree(t *testing.T) {
	f := newFake(t, DefaultCaps(), 1)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithCancel(context.Background())
			ch, _ := f.Subscribe(ctx, "c")
			_ = f.Publish(ctx, "c", Event{Type: "t"})
			_ = f.Publish(ctx, "c", Event{Type: "t"})
			cancel()
			for range ch {
			}
		}()
	}
	wg.Wait()
}
