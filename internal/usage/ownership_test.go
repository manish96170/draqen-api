package usage

import (
	"context"
	"testing"
	"time"
)

// applyGate lets a test hold a flush right after its rows are stored.
type applyGate struct {
	*fakeStore
	applied chan struct{}
	release chan struct{}
}

func (s *applyGate) Apply(ctx context.Context, rows []Row) ([]Stored, error) {
	out, err := s.fakeStore.Apply(ctx, rows)
	if err == nil && s.applied != nil {
		s.applied <- struct{}{}
		<-s.release
	}
	return out, err
}

func readAsync(r *rig) chan Reading {
	ch := make(chan Reading, 1)
	go func() {
		rd, err := r.e.Read(context.Background(), ws, "translation_chars", "")
		if err != nil {
			panic(err)
		}
		ch <- rd
	}()
	return ch
}

// Success window: the rows are stored but the flush has not switched ownership yet. A Read must see (old store, in flight) or
// (new store, nothing in flight), never the new store plus the same cells in flight.
func TestReadNeverDoubleCountsAfterApply(t *testing.T) {
	r := newRig(t, Config{})
	g := &applyGate{fakeStore: r.st, applied: make(chan struct{}), release: make(chan struct{})}
	r.e.d.Store = g
	r.e.Add(ws, "translation_chars", "", 40)
	flushed := make(chan error, 1)
	go func() { flushed <- r.e.Flush(context.Background()) }()
	<-g.applied
	rd := readAsync(r)
	select {
	case v := <-rd:
		if v.Value != 40 {
			t.Fatalf("read inside the success window = %+v, want 40 (double count)", v)
		}
	case <-time.After(50 * time.Millisecond): // waiting for the switch is allowed
	}
	close(g.release)
	if err := <-flushed; err != nil {
		t.Fatal(err)
	}
	if v := <-rd; v.Value != 40 {
		t.Fatalf("read across the flush = %+v, want 40", v)
	}
	if v, _ := r.e.Read(context.Background(), ws, "translation_chars", ""); v.Value != 40 || v.Buffered != 0 {
		t.Fatalf("after the flush = %+v", v)
	}
}

// Failure window: restore put the cells back in the buffer while they are still in flight; the read must not count them twice.
func TestReadNeverDoubleCountsAfterRestore(t *testing.T) {
	r := newRig(t, Config{})
	r.st.err = errBoom
	r.e.Add(ws, "translation_chars", "", 40)
	type res struct {
		rd  Reading
		err error
	}
	out := make(chan res, 1)
	r.e.hook = func(stage string) {
		if stage != "restored" {
			return
		}
		r.st.mu.Lock()
		r.st.err = nil // the store is readable again for the read inside the window
		r.st.mu.Unlock()
		go func() {
			rd, err := r.e.Read(context.Background(), ws, "translation_chars", "")
			out <- res{rd, err}
		}()
		time.Sleep(50 * time.Millisecond) // a correct Read waits for the switch; a broken one answers now with 80
	}
	if err := r.e.Flush(context.Background()); err == nil {
		t.Fatal("want the flush error")
	}
	got := <-out
	if got.err != nil || got.rd.Value != 40 {
		t.Fatalf("read across the failure window = %+v %v, want 40 (never 80)", got.rd, got.err)
	}
	if v, _ := r.e.Read(context.Background(), ws, "translation_chars", ""); v.Value != 40 {
		t.Fatalf("after the failed flush = %+v, want 40", v)
	}
}
