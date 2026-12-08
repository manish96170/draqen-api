package translation_test

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/translation"
)

func reserved100(t *testing.T) (*translation.Budget, translation.Reservation, func() (int64, int, int64)) {
	t.Helper()
	b, led, m, _ := newBudget(t, i64(1000))
	res, err := b.Reserve(ctx, wsA, translation.Provider{ID: "a", HardCap: true}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b, res, func() (int64, int, int64) {
		u := led.Usage(wsA, t0, "a")
		return u.Chars, u.CacheHits, m.plan.Load()
	}
}

func TestMixedRequestAppliesHitsAndCommitInBothOrders(t *testing.T) {
	for _, hitsFirst := range []bool{true, false} {
		b, res, get := reserved100(t)
		hits := func() { _ = b.RecordHits(ctx, wsA, "a", "r1", 3, 40) }
		commit := func() { _ = b.Commit(ctx, res, translation.Outcome{RequestID: "r1", Billed: 80, Requests: 1}) }
		if hitsFirst {
			hits()
			commit()
		} else {
			commit()
			hits()
		}
		if chars, h, plan := get(); chars != 80 || h != 3 || plan != 80 {
			t.Fatalf("hitsFirst=%v: chars=%d hits=%d meter=%d", hitsFirst, chars, h, plan)
		}
	}
}

func TestReservationIsSettledOnce(t *testing.T) {
	steps := map[string][]string{
		"commit-release": {"commit", "release"},
		"release-commit": {"release", "commit"},
		"double-commit":  {"commit", "commit"},
		"double-release": {"release", "release"},
	}
	for name, seq := range steps {
		b, res, get := reserved100(t)
		for _, s := range seq {
			if s == "commit" {
				_ = b.Commit(ctx, res, translation.Outcome{RequestID: "r1", Billed: 80, Requests: 1})
			} else {
				_ = b.Release(ctx, res, "r1", true)
			}
		}
		want := int64(80)
		if seq[0] == "release" {
			want = 0
		}
		if chars, _, _ := get(); chars != want {
			t.Errorf("%s: chars = %d, want %d", name, chars, want)
		}
	}
}

func TestOwnEndpointExclusionIsAutomatic(t *testing.T) {
	b, led, _, _ := newBudget(t, i64(100))
	own := translation.Provider{ID: "own", OwnEndpoint: true, HardCap: true}
	if _, err := b.Reserve(ctx, wsA, own, 900, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Reserve(ctx, wsA, translation.Provider{ID: "ext", HardCap: true}, 100, nil); err != nil {
		t.Fatalf("own endpoint chars counted against the plan although the caller passed no list: %v", err)
	}
	if _, err := b.Reserve(ctx, wsB, translation.Provider{ID: "ext", HardCap: true}, 100, nil); err != nil {
		t.Fatal(err)
	}
	if led.Usage(wsA, t0, "own").Chars != 900 {
		t.Fatal("own usage not metered")
	}
}

func TestCacheKeyRejectsColonInProviderFields(t *testing.T) {
	for _, mut := range []func(*translation.KeyInput){
		func(k *translation.KeyInput) { k.ProviderKind = "a:b" },
		func(k *translation.KeyInput) { k.ProviderID = "b:c" },
	} {
		in := baseKey()
		mut(&in)
		if _, err := translation.CacheKey(in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}
