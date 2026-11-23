package fracindex

import (
	"math/rand"
	"slices"
	"sort"
	"testing"
)

func TestVectors(t *testing.T) {
	for _, c := range [][3]string{
		{"", "", "V"}, {"V", "", "k"}, {"", "V", "F"}, {"V", "W", "VV"}, {"V", "VV", "VF"}, {"", "0V", "0F"},
	} {
		if got := Between(c[0], c[1]); got != c[2] {
			t.Errorf("Between(%q,%q)=%q want %q", c[0], c[1], got, c[2])
		}
	}
	if got := BetweenN("", "", 3); !slices.Equal(got, []string{"F", "V", "k"}) {
		t.Errorf("BetweenN = %v", got)
	}
}

func TestErrors(t *testing.T) {
	for _, c := range [][2]string{{"b", "a"}, {"a", "a"}} {
		if _, err := TryBetween(c[0], c[1]); err != ErrOrder {
			t.Errorf("%v: %v", c, err)
		}
	}
	for _, c := range [][2]string{{"a0", ""}, {"", "a-"}, {"~", ""}} {
		if _, err := TryBetween(c[0], c[1]); err != ErrAlphabet {
			t.Errorf("%v: %v", c, err)
		}
	}
	defer func() {
		if recover() == nil {
			t.Fatal("Between must panic on bad order")
		}
	}()
	Between("b", "a")
}

func insertRandom(r *rand.Rand, keys []string) []string {
	i := r.Intn(len(keys) + 1)
	lo, hi := "", ""
	if i > 0 {
		lo = keys[i-1]
	}
	if i < len(keys) {
		hi = keys[i]
	}
	k := Between(lo, hi)
	if k <= lo || (hi != "" && k >= hi) || k[len(k)-1] == '0' {
		panic("between violated: " + lo + " < " + k + " < " + hi)
	}
	return slices.Insert(keys, i, k)
}

func TestFuzzInvariants(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	keys := []string{}
	for i := 0; i < 10000; i++ {
		keys = insertRandom(r, keys)
	}
	if !sort.StringsAreSorted(keys) {
		t.Fatal("order broken")
	}
}

// 100 lists x 10k random inserts = 1M inserts: total order and no collisions per list.
func TestMillionRandomInserts(t *testing.T) {
	if testing.Short() {
		t.Skip("1M inserts; run in CI without -short")
	}
	maxLen := 0
	for s := int64(0); s < 100; s++ {
		r := rand.New(rand.NewSource(s))
		keys := make([]string, 0, 10000)
		for i := 0; i < 10000; i++ {
			keys = insertRandom(r, keys)
		}
		if !sort.StringsAreSorted(keys) {
			t.Fatalf("list %d not sorted", s)
		}
		for i := 1; i < len(keys); i++ {
			if keys[i] == keys[i-1] {
				t.Fatalf("list %d collision %q", s, keys[i])
			}
			maxLen = max(maxLen, len(keys[i]))
		}
	}
	t.Logf("max key length %d", maxLen)
}

func TestSameNeighbourGrowth(t *testing.T) {
	lo, hi, rebalances := "V", "W", 0
	for i := 0; i < 1000; i++ {
		k, err := TryBetween(lo, hi)
		if err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
		if len(k) > 40 { // RULE-7: the caller rebalances the window
			hi, rebalances = "W", rebalances+1
			continue
		}
		hi = k
	}
	t.Logf("1000 inserts above same neighbour: %d rebalances", rebalances)
}
