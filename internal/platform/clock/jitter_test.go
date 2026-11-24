package clock

import "testing"

func TestJitterRange(t *testing.T) {
	for i := 0; i < 1000; i++ {
		if v := Jitter(); v < 0 || v >= 1 {
			t.Fatalf("Jitter() = %v, want [0,1)", v)
		}
	}
}
