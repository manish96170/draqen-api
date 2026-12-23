package usage

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

type readResult struct {
	rd  Reading
	err error
}

// windowProbe starts one Read from inside a flush's ownership window and proves, without sleeping, what that Read did there. The reader
// signals "enter" when it has reached the window (loaded its stored total, about to take the ownership lock); the probe then lets it run for a
// bounded number of scheduler turns. A correct Read blocks on the lock, so "validated" cannot fire until the flush has left the window; a Read
// without the lock validates inside the window, which the probe records.
type windowProbe struct {
	e           *Engine
	entered     chan struct{}
	validated   chan struct{}
	inWindow    atomic.Bool
	validatedIn atomic.Bool
	out         chan readResult
}

func newProbe(e *Engine) *windowProbe {
	p := &windowProbe{e: e, entered: make(chan struct{}, 1), validated: make(chan struct{}, 1), out: make(chan readResult, 1)}
	e.readHook = func(stage string) {
		switch stage {
		case "enter":
			select {
			case p.entered <- struct{}{}:
			default:
			}
		case "validated":
			if p.inWindow.Load() {
				p.validatedIn.Store(true)
			}
			select {
			case p.validated <- struct{}{}:
			default:
			}
		}
	}
	return p
}

// open is called from the flush hook, inside the ownership window.
func (p *windowProbe) open() {
	p.inWindow.Store(true)
	go func() {
		rd, err := p.e.Read(context.Background(), ws, "translation_chars", "")
		p.out <- readResult{rd, err}
	}()
	<-p.entered // barrier: the reader is at the window, not merely scheduled somewhere
	deadline := time.Now().Add(20 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-p.validated:
			return // only a Read without the ownership lock gets here
		default:
			runtime.Gosched()
		}
	}
}

func (p *windowProbe) close(t *testing.T, want int64) {
	t.Helper()
	got := <-p.out
	if p.validatedIn.Load() {
		t.Fatal("the Read validated inside the flush ownership window: it must block until the flush has switched ownership")
	}
	if got.err != nil || got.rd.Value != want {
		t.Fatalf("read across the window = %+v %v, want exactly %d (single count)", got.rd, got.err, want)
	}
	p.e.readHook = nil
	if v, _ := p.e.Read(context.Background(), ws, "translation_chars", ""); v.Value != want {
		t.Fatalf("after the flush = %+v, want %d", v, want)
	}
}

// Success window: rows are stored and the cache is cleared, but the cells have not left flight. A Read here would add them twice.
func TestReadNeverDoubleCountsAfterApply(t *testing.T) {
	r := newRig(t, Config{})
	p := newProbe(r.e)
	r.e.hook = func(stage string) {
		switch stage {
		case "cleared":
			p.open()
		case "left":
			p.inWindow.Store(false) // the flush is about to release the lock: a Read validating after this is correct
		}
	}
	r.e.Add(ws, "translation_chars", "", 40)
	if err := r.e.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.close(t, 40)
}

// Failure window: restore put the cells back in the buffer while they are still in flight. A Read here would count them twice.
func TestReadNeverDoubleCountsAfterRestore(t *testing.T) {
	r := newRig(t, Config{})
	p := newProbe(r.e)
	r.st.err = errBoom
	r.e.Add(ws, "translation_chars", "", 40)
	r.e.hook = func(stage string) {
		switch stage {
		case "restored":
			r.st.mu.Lock()
			r.st.err = nil // the store is readable again for the Read inside the window
			r.st.mu.Unlock()
			p.open()
		case "left":
			p.inWindow.Store(false)
		}
	}
	if err := r.e.Flush(context.Background()); err == nil {
		t.Fatal("want the flush error")
	}
	p.close(t, 40)
}
