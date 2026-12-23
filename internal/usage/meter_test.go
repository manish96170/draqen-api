package usage

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAddFlushRead(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.e.Add(ws, "api_requests", "", 3)
	r.e.Add(ws, "api_requests", "", 4)
	rd, err := r.e.Read(ctx, ws, "api_requests", "")
	if err != nil || rd.Buffered != 7 || rd.Value != 7 {
		t.Fatalf("read before flush = %+v, %v", rd, err)
	}
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rd, _ = r.e.Read(ctx, ws, "api_requests", "")
	if rd.Stored != 7 || rd.Buffered != 0 || rd.Value != 7 {
		t.Fatalf("read after flush = %+v", rd)
	}
}

func TestAddRejectsInvalid(t *testing.T) {
	r := newRig(t, Config{})
	r.e.Add(ws, "nope", "", 1)
	r.e.Add(ws, "storage_bytes", "", 1) // a gauge is never added
	r.e.Add(ws, "api_requests", "", 0)
	r.e.Add(ws, "api_requests", "", -5)
	r.e.Add(uuid.Nil, "api_requests", "", 1)
	r.e.Add(ws, "api_requests", "\xff", 1)
	if got := r.e.Dropped(); got != 6 {
		t.Fatalf("dropped = %d, want 6", got)
	}
	if err := r.e.Flush(context.Background()); err != nil || r.st.applied != 0 {
		t.Fatalf("an empty buffer must not write: %v applied=%d", err, r.st.applied)
	}
}

func TestFullBufferDropsNewKeysOnly(t *testing.T) {
	r := newRig(t, Config{MaxKeys: 2})
	r.e.Add(ws, "api_requests", "a", 1)
	r.e.Add(ws, "api_requests", "b", 1)
	r.e.Add(ws, "api_requests", "c", 1) // third key is dropped
	r.e.Add(ws, "api_requests", "a", 1) // an admitted key still counts
	if r.e.Dropped() != 1 {
		t.Fatalf("dropped = %d, want 1", r.e.Dropped())
	}
	rd, _ := r.e.Read(context.Background(), ws, "api_requests", "a")
	if rd.Buffered != 2 {
		t.Fatalf("a = %d, want 2", rd.Buffered)
	}
}

func TestFailedFlushKeepsAndDoesNotDoubleCount(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.e.Add(ws, "api_requests", "", 5)
	r.st.err = errBoom
	if err := r.e.Flush(ctx); err == nil {
		t.Fatal("want error")
	}
	r.e.Add(ws, "api_requests", "", 2)
	r.st.err = nil
	if err := r.e.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.Total(ctx, ws, monthStart(t0), "api_requests", ""); got != 7 {
		t.Fatalf("stored = %d, want 7", got)
	}
}

func TestUnreadableLimitFailsFlushAndKeepsRows(t *testing.T) {
	r := newRig(t, Config{})
	ctx := context.Background()
	r.e.Add(ws, "translation_chars", "", 1)
	r.lim.e = errBoom
	if err := r.e.Flush(ctx); err == nil {
		t.Fatal("an unreadable limit must fail the flush")
	}
	if r.st.applied != 0 {
		t.Fatal("counters must not be committed without a limit")
	}
	r.lim.e = nil
	if err := r.e.Flush(ctx); err != nil || r.st.applied != 1 {
		t.Fatalf("retry: %v applied=%d", err, r.st.applied)
	}
}

func TestSizeTriggerKicks(t *testing.T) {
	r := newRig(t, Config{FlushAt: 3})
	r.e.Add(ws, "api_requests", "", 1)
	r.e.Add(ws, "api_requests", "", 1)
	select {
	case <-r.e.kick:
		t.Fatal("kick before the trigger")
	default:
	}
	r.e.Add(ws, "api_requests", "", 1)
	select {
	case <-r.e.kick:
	default:
		t.Fatal("no kick at 3 increments")
	}
}

func TestStartCloseFlushes(t *testing.T) {
	r := newRig(t, Config{FlushEvery: time.Hour})
	r.e.Start()
	r.e.Start()
	r.e.Add(ws, "api_requests", "", 9)
	if err := r.e.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.Total(context.Background(), ws, monthStart(t0), "api_requests", ""); got != 9 {
		t.Fatalf("shutdown flush stored %d", got)
	}
	r.e.Add(ws, "api_requests", "", 1)
	if r.e.Dropped() != 1 {
		t.Fatal("an Add after Close is dropped")
	}
}
