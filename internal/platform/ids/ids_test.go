package ids

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

func TestNewIsV7AndMonotonic(t *testing.T) {
	prev := New()
	for i := 0; i < 100000; i++ {
		u := New()
		if u.Version() != 7 || u.Variant() != uuid.RFC4122 {
			t.Fatalf("bad version/variant %v", u)
		}
		if bytes.Compare(prev[:], u[:]) >= 0 {
			t.Fatalf("not increasing: %v then %v", prev, u)
		}
		prev = u
	}
}

func TestNewConcurrentUniqueAndPerGoroutineOrdered(t *testing.T) {
	const g, n = 16, 5000
	out := make([][]uuid.UUID, g)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < n; j++ {
				out[i] = append(out[i], New())
			}
		}()
	}
	wg.Wait()
	seen := map[uuid.UUID]bool{}
	for _, l := range out {
		for j, u := range l {
			if seen[u] {
				t.Fatalf("duplicate %v", u)
			}
			seen[u] = true
			if j > 0 && bytes.Compare(l[j-1][:], u[:]) >= 0 {
				t.Fatal("goroutine order broken")
			}
		}
	}
}

func TestNewAtOrderedByTime(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prev := NewAt(base)
	if prev.Time() == 0 || prev.Version() != 7 {
		t.Fatal("bad NewAt")
	}
	for i := 1; i < 1000; i++ {
		u := NewAt(base.Add(time.Duration(i) * time.Millisecond))
		if bytes.Compare(prev[:], u[:]) >= 0 {
			t.Fatalf("not ordered at %d", i)
		}
		prev = u
	}
	sec, nsec := NewAt(base).Time().UnixTime()
	if time.Unix(sec, nsec).UTC().UnixMilli() != base.UnixMilli() {
		t.Fatal("timestamp not embedded")
	}
}

func TestSeededDeterministicAndMonotonicOnFrozenClock(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a, b := Seeded(7, clock.Fake(start)), Seeded(7, clock.Fake(start))
	other := Seeded(8, clock.Fake(start))
	prev := uuid.Nil
	differs := false
	for i := 0; i < 10000; i++ { // beyond 4096 forces the counter overflow path
		x := a()
		if x != b() {
			t.Fatal("same seed diverged")
		}
		if x != other() {
			differs = true
		}
		if bytes.Compare(prev[:], x[:]) >= 0 {
			t.Fatalf("not increasing at %d", i)
		}
		prev = x
	}
	if !differs {
		t.Fatal("different seeds equal")
	}
}

func TestSeededFollowsClock(t *testing.T) {
	f := clock.Fake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	g := Seeded(1, f)
	u1 := g()
	f.Advance(time.Hour)
	u2 := g()
	if bytes.Compare(u1[:], u2[:]) >= 0 || u2.Time() <= u1.Time() {
		t.Fatal("ids must follow clock")
	}
}
