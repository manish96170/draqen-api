package usage

import (
	"context"
	"testing"
)

func TestAddHotPathZeroAllocs(t *testing.T) {
	r := newRig(t, Config{FlushAt: 1 << 30})
	r.e.Add(ws, "api_requests", "", 1) // the first Add creates the cell
	if got := testing.AllocsPerRun(1000, func() { r.e.Add(ws, "api_requests", "", 1) }); got != 0 {
		t.Fatalf("Add allocates %v per call, want 0", got)
	}
	if got := testing.AllocsPerRun(1000, func() { r.e.Add(ws, "api_requests", "provider:x", 1) }); got > 0 {
		t.Fatalf("Add with a dimension allocates %v per call, want 0", got)
	}
}

func BenchmarkAdd(b *testing.B) {
	r := newRig(b, Config{FlushAt: 1 << 30})
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			r.e.Add(ws, "api_requests", "", 1)
		}
	})
}

func BenchmarkFlush10kRows(b *testing.B) {
	r := newRig(b, Config{FlushAt: 1 << 30, MaxKeys: 20000})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for d := 0; d < 10000; d++ {
			r.e.Add(ws, "api_requests", dimName(d), 1)
		}
		if err := r.e.Flush(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
}

func dimName(i int) string {
	const digits = "0123456789"
	b := [5]byte{}
	for j := range b {
		b[len(b)-1-j] = digits[i%10]
		i /= 10
	}
	return string(b[:])
}

// Steady state at 10k Add per round across existing cells: no allocation at all, and the flush is one batch of 10k rows (a counter, not a
// clock, so the check cannot flake).
func TestSteadyState10kAddsZeroAllocsAndOneBatchFlush(t *testing.T) {
	r := newRig(t, Config{FlushAt: 1 << 30, MaxKeys: 20000})
	dims := make([]string, 10000)
	for i := range dims {
		dims[i] = dimName(i)
		r.e.Add(ws, "api_requests", dims[i], 1) // creates the cells
	}
	if got := testing.AllocsPerRun(5, func() {
		for _, d := range dims {
			r.e.Add(ws, "api_requests", d, 1)
		}
	}); got != 0 {
		t.Fatalf("10k Adds allocate %v, want 0", got)
	}
	if err := r.e.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if r.st.applied != 1 || len(r.st.last) != 10000 {
		t.Fatalf("flush = %d batches, %d rows; want 1 batch of 10000", r.st.applied, len(r.st.last))
	}
	for i := 1; i < len(r.st.last); i++ {
		if r.st.last[i].Dimension < r.st.last[i-1].Dimension {
			t.Fatal("rows must be sorted by primary key for a stable lock order")
		}
	}
}
