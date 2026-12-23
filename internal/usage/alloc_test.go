package usage

import "testing"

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
