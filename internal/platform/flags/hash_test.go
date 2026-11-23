package flags_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/flags"
)

func id(n int) uuid.UUID { return uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n)) }

func TestGoldenBuckets(t *testing.T) {
	golden := []struct {
		key  string
		n    int
		want int
	}{{"f21.sync_two_way", 0, 68}, {"f21.sync_two_way", 1, 21}, {"f21.sync_two_way", 2, 91}, {"f21.sync_two_way", 3, 88}, {"platform.ratelimit_enforce", 1, 64}, {"platform.ratelimit_enforce", 2, 0}, {"mcp.enabled", 7, 46}, {"mcp.enabled", 12345, 54}}
	for _, g := range golden {
		if got := flags.Bucket(g.key, id(g.n)); got != g.want {
			t.Errorf("Bucket(%q, %d) = %d, want %d (rollouts would move)", g.key, g.n, got, g.want)
		}
	}
}

func TestRolloutMonotoneAndRoughlyUniform(t *testing.T) {
	in := 0
	for n := 0; n < 20000; n++ {
		b := flags.Bucket("f21.sync_two_way", id(n))
		if b < 0 || b > 99 {
			t.Fatalf("bucket out of range: %d", b)
		}
		if b < 10 {
			in++
		}
	}
	if in < 1800 || in > 2200 {
		t.Fatalf("10%% rollout hit %d of 20000", in)
	}
}
