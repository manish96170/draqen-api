//go:build dbtest

package store_test

import (
	"errors"
	"testing"

	"github.com/manish96170/draqen-api/internal/translation"
)

func hitOutcome() translation.Outcome {
	return translation.Outcome{RequestID: "r1", Requests: 1, CacheHits: 3, CacheHitChars: 40, HitsOnly: true}
}

func TestLedgerMixedRequestInBothOrders(t *testing.T) {
	for _, hitsFirst := range []bool{true, false} {
		l, h := newLedger(t)
		res, _ := l.Reserve(bg, req(wsA, "a", 100))
		commit := translation.Outcome{RequestID: "r1", Billed: 80, Requests: 1}
		first, second := hitOutcome(), commit
		if !hitsFirst {
			first, second = commit, hitOutcome()
		}
		for _, o := range []translation.Outcome{first, second} {
			if ok, err := l.Commit(bg, res, o); err != nil || !ok {
				t.Fatalf("applied=%v err=%v", ok, err)
			}
		}
		if used(t, h, wsA, "a") != 80 || scalar(t, h, wsA, "SELECT cache_hits FROM translation_usage WHERE provider = 'a'") != 3 ||
			scalar(t, h, wsA, "SELECT requests FROM translation_usage WHERE provider = 'a'") != 2 {
			t.Fatalf("hitsFirst=%v: chars=%d", hitsFirst, used(t, h, wsA, "a"))
		}
	}
}

func TestLedgerReservationIsSettledOnce(t *testing.T) {
	commit := translation.Outcome{RequestID: "r1", Billed: 80, Requests: 1}
	release := translation.Outcome{RequestID: "r1", Failures: 1}
	cases := map[string]struct {
		seq  []translation.Outcome
		want int64
	}{
		"commit-release": {[]translation.Outcome{commit, release}, 80},
		"release-commit": {[]translation.Outcome{release, commit}, 0},
		"double-commit":  {[]translation.Outcome{commit, commit}, 80},
		"double-release": {[]translation.Outcome{release, release}, 0},
	}
	for name, c := range cases {
		l, h := newLedger(t)
		res, _ := l.Reserve(bg, req(wsA, "a", 100))
		for _, o := range c.seq {
			if _, err := l.Commit(bg, res, o); err != nil {
				t.Fatal(err)
			}
		}
		if got := used(t, h, wsA, "a"); got != c.want {
			t.Errorf("%s: chars = %d, want %d", name, got, c.want)
		}
	}
}

func TestPgPurgeRejectsBadArguments(t *testing.T) {
	c, _ := newPgCache(t)
	for _, a := range [][2]int{{-1, 10}, {30, 0}, {30, -5}} {
		if _, err := c.Purge(bg, wsA, a[0], a[1]); !errors.Is(err, translation.ErrBadPurge) {
			t.Errorf("%v: %v", a, err)
		}
	}
}
