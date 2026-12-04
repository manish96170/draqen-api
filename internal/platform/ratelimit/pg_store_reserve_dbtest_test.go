//go:build dbtest

package ratelimit_test

import (
	"fmt"
	"math"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// R2-B01: the reservation reads the room and takes it under the bucket's lock, which Merge takes too. 50 instances ask for 15 of a bucket with
// 80 free: the grants add up to 80, no more, and a merge racing the reservations cannot slip between the read and the write.
func TestReservationsNeverExceedTheRoom(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "slice")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 20, Capacity: 100, Batch: "seed"}}); err != nil {
		t.Fatal(err)
	}
	e.ahead(t)
	var mu sync.Mutex
	total := 0.0
	noErr(t, parallel(50, func(int) error {
		r, err := s.Reserve(bg, []ratelimit.Reservation{{Key: k, Want: 15, Capacity: 100}})
		if err == nil {
			mu.Lock()
			total += r[0].Granted
			mu.Unlock()
		}
		return err
	}))
	if total != 80 {
		t.Fatalf("granted %v, want exactly the 80 that were free", total)
	}
	if got := e.level(t, s, k); got != 100 {
		t.Fatalf("level %v, want 100", got)
	}
	r, err := s.Reserve(bg, []ratelimit.Reservation{{Key: k, Want: 15, Capacity: 100}})
	if err != nil || r[0].Granted != 0 || r[0].Level != 100 {
		t.Fatalf("a full bucket grants nothing: %+v %v", r, err)
	}
}

// A reservation on a cold bucket creates it, grants at most the capacity and keeps keys of two workspaces apart; the lease read of a cold bucket
// is level 0, creates no row and returns no time.
func TestReservationColdBucketAndLeaseRead(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	m, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "cold"), Capacity: 10}})
	if err != nil || m[0].Level != 0 || !m[0].At.IsZero() || e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`) != 0 {
		t.Fatalf("lease read of a cold bucket: %+v %v", m, err)
	}
	r, err := s.Reserve(bg, []ratelimit.Reservation{{Key: key(wsA, "cold"), Want: 50, Capacity: 10}, {Key: key(wsB, "cold"), Want: 3, Capacity: 10}})
	if err != nil || r[0].Granted != 10 || r[1].Granted != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []float64{-1, math.NaN(), math.Inf(1)} {
		if _, err := s.Reserve(bg, []ratelimit.Reservation{{Key: key(wsA, "x"), Want: bad, Capacity: 10}}); err == nil {
			t.Fatalf("want %v accepted", bad)
		}
	}
}

// Reservations over overlapping sets in opposite orders do not deadlock either.
func TestReservationsOverlappingSetsDoNotDeadlock(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	var up, down []ratelimit.Reservation
	for i := 0; i < 6; i++ {
		r := ratelimit.Reservation{Key: key(wsA, fmt.Sprint("r", i)), Want: 1, Capacity: 1e6}
		up, down = append(up, r), append([]ratelimit.Reservation{r}, down...)
	}
	noErr(t, parallel(20, func(i int) error {
		rs := up
		if i%2 == 1 {
			rs = down
		}
		_, err := s.Reserve(bg, rs)
		return err
	}))
}
