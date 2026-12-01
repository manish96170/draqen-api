//go:build dbtest

package security

import "testing"

func TestSkipListIsExactAndNeverSilent(t *testing.T) {
	const k = "public.demo|k2:|23514|demo_check"
	allow := map[string]skipEntry{}
	if f := skipFailuresIn(allow, []string{k}); len(f) != 1 || f[0] != "seed shape refused by a constraint and not listed in skipAllow: "+k {
		t.Fatalf("an unlisted skip must fail: %v", f)
	}
	allow[k] = skipEntry{"F00", "the check couples two columns"}
	if f := skipFailuresIn(allow, []string{k}); len(f) != 0 {
		t.Fatalf("a listed skip that happens must pass: %v", f)
	}
	mustContain(t, skipFailuresIn(allow, nil), "skipAllow entry "+k+" no longer happens (stale)")
	allow[k] = skipEntry{" ", "reason"}
	mustContain(t, skipFailuresIn(allow, []string{k}), "needs an owner and a reason")
}

// TestUnlistedConstraintSkipFailsTheRun: a constraint that refuses a layout of a table that is not in skipAllow turns the whole suite red.
func TestUnlistedConstraintSkipFailsTheRun(t *testing.T) {
	mustReport(t, mutated(t, `ALTER TABLE public.usage_counters ADD CONSTRAINT never_filled CHECK (limit_snapshot IS NULL)`),
		"seed shape refused by a constraint and not listed in skipAllow: public.usage_counters|k2:|23514|never_filled")
}
