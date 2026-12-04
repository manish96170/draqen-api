//go:build dbtest

package ratelimit_test

import (
	"strings"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/ratelimit"
)

// U97-06: valid rows of one key add up to a saturated column, not a wrapped one.
func TestUsageAggregateSaturates(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	r := urow(wsA, time.Now(), 2147483647, 5, "ovf")
	r.Throttled, r.Errors, r.MaxCost = 2147483647, 2147483647, 2147483647
	if err := s.AddUsage(bg, []ratelimit.UsageRow{r, r}); err != nil {
		t.Fatal(err)
	}
	if g := usageRows(t, e); len(g) != 1 || g[0].Requests != 2147483647 || g[0].Throttled != 2147483647 || g[0].Errors != 2147483647 || g[0].MaxCost != 2147483647 {
		t.Fatalf("wrapped: %+v", g)
	}
}

// U97-08: refusals name no workspace, batch or id.
func TestRefusalsCarryNoIdentifiers(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	h := time.Now()
	bad := urow(wsA, h, 1, 1, "private-batch")
	bad.CredKind = "bad"
	errs := []error{s.AddUsage(bg, []ratelimit.UsageRow{bad})}
	ok := urow(wsA, h, 1, 1, "private-batch")
	_ = s.AddUsage(bg, []ratelimit.UsageRow{ok})
	ok.Requests = 2
	errs = append(errs, s.AddUsage(bg, []ratelimit.UsageRow{ok}))
	_, err := s.Merge(bg, []ratelimit.Delta{{Key: key(wsA, "private-id"), Cost: 1, Capacity: 0, Batch: "private-batch"}})
	for _, err2 := range append(errs, err) {
		if err2 == nil || strings.Contains(err2.Error(), "private") || strings.Contains(err2.Error(), wsA.String()) {
			t.Errorf("error missing or leaking: %v", err2)
		}
	}
}

// U97-01: concurrent reservations with a capacity that keeps changing never leave the bucket above the capacity of the last one.
func TestConcurrentReservationsWithChangingCapacity(t *testing.T) {
	e := startPG(t)
	s, _ := e.store(t)
	k := key(wsA, "moving")
	if _, err := s.Merge(bg, []ratelimit.Delta{{Key: k, Cost: 900, Capacity: 360000}}); err != nil {
		t.Fatal(err)
	}
	noErr(t, parallel(20, func(i int) error {
		_, err := s.Reserve(bg, []ratelimit.Reservation{{Key: k, Want: 100, Capacity: 1000}})
		return err
	}))
	if got := e.level(t, s, k); got > 1000.01 {
		t.Fatalf("level %v above the capacity 1000", got)
	}
}
