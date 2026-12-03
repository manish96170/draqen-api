//go:build dbtest

package ratelimit_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// Input the definer would refuse (or accept wrongly) is refused first, with ErrInvalid, and writes nothing.
func TestInvalidInputIsRefusedBeforeTheDatabase(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "v")
	long := strings.Repeat("a", 218)
	cases := map[string]ratelimit.Delta{
		"kind":      {Key: ratelimit.BucketKey{Workspace: wsA, Kind: "root", ID: "x", Dim: "requests"}, Capacity: 1},
		"empty dim": {Key: ratelimit.BucketKey{Workspace: wsA, Kind: "user", ID: "x"}, Capacity: 1}, "long id": {Key: key(wsA, long), Capacity: 1},
		"nul id": {Key: key(wsA, "a\x00b"), Capacity: 1}, "bad utf8": {Key: key(wsA, "a\xffb"), Capacity: 1},
		"nan": {Key: k, Cost: math.NaN(), Capacity: 1}, "inf": {Key: k, Cost: math.Inf(-1), Capacity: 1}, "huge": {Key: k, Cost: 2e9, Capacity: 1},
		"capacity 0": {Key: k, Cost: 1}, "capacity nan": {Key: k, Cost: 1, Capacity: math.NaN()}, "capacity huge": {Key: k, Capacity: 2e9},
		"long batch": {Key: k, Cost: 1, Capacity: 1, Batch: strings.Repeat("b", 201)},
	}
	for name, d := range cases {
		if _, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "fine"), Cost: 1, Capacity: 1}, d}); !errors.Is(err, ratelimit.ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	if n := e.scalar(t, `SELECT count(*) FROM rate_limit_buckets`); n != 0 {
		t.Fatalf("%d buckets written by refused calls (the valid delta of each call must not survive)", n)
	}
	edge := key(wsA, strings.Repeat("é", 108)+"a") // 217 bytes
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: edge, Cost: 1, Capacity: 1}, {Key: key(wsA, ""), Cost: 1, Capacity: 1}}); err != nil {
		t.Fatalf("the longest id and the empty id are valid: %v", err)
	}
}

// The database clock leaks the bucket (no fixture): capacity 3600 per hour is one unit per second.
func TestRealClockLeaks(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "real")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 3, Capacity: 3600, Batch: "r"}}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	m, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Capacity: 3600}})
	if err != nil || m[0].Level > 1.9 || m[0].Level < 1.3 || m[0].At.IsZero() {
		t.Fatalf("level after 1.2 s: %+v %v, want about 1.8", m, err)
	}
}
