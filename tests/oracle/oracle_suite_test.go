package oracle_test

import (
	"context"
	"testing"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/testkit/oracle"
)

// registry is the suite registry. F04-U36 registers the first real endpoints from a sibling file; until then only the synthetic endpoint
// below is compared, and the report says so.
var registry = &oracle.Registry{}

func newWorld(leak string) *world { return &world{leak: leak, t: time.Unix(0, 0)} }

func init() {
	if err := registry.Register(newWorld("").endpoint("synthetic.clean")); err != nil {
		panic(err)
	}
}

func opts(w *world) oracle.Options { return oracle.Options{Now: w.now, StrictTiming: true} }

// TestSuite runs the registry; it fails on any finding and on an empty registry, and logs how many endpoints were compared.
func TestSuite(t *testing.T) {
	rep := oracle.Run(context.Background(), registry, oracle.Options{StrictTiming: false})
	t.Log(rep.String())
	if err := rep.Err(); err != nil {
		t.Fatal(err)
	}
	if rep.Compared < 1 {
		t.Fatal("suite compared nothing")
	}
}

// TestSelfTestCatchesEveryLeak is the guard of the suite: every synthetic defect must be caught with the expected kind. If the comparison is
// removed (see the mutation script in the PR) this test fails.
func TestSelfTestCatchesEveryLeak(t *testing.T) {
	cases := map[string]oracle.Kind{
		"status": oracle.KindStatus, "byte": oracle.KindBody, "header": oracle.KindHeader, "timing": oracle.KindTiming,
		"count": oracle.KindCount, "group": oracle.KindGroup, "order": oracle.KindOrder, "cursor": oracle.KindCursor,
		"moved": oracle.KindMoved, "error": oracle.KindError, "nodim": oracle.KindFixture, "noop-hide": oracle.KindFixture, "status200": oracle.KindStatus,
	}
	for leak, kind := range cases {
		t.Run(leak, func(t *testing.T) {
			w, r := newWorld(leak), &oracle.Registry{}
			if err := r.Register(w.endpoint("leaky." + leak)); err != nil {
				t.Fatal(err)
			}
			rep := oracle.Run(context.Background(), r, opts(w))
			if !rep.Has(kind) {
				t.Fatalf("leak %q not caught as %s: %s", leak, kind, rep)
			}
			if rep.Err() == nil {
				t.Fatal("a leak must fail the run")
			}
		})
	}
}

func TestCleanSyntheticPasses(t *testing.T) {
	w, r := newWorld(""), &oracle.Registry{}
	if err := r.Register(w.endpoint("clean")); err != nil {
		t.Fatal(err)
	}
	rep := oracle.Run(context.Background(), r, opts(w))
	if err := rep.Err(); err != nil || rep.Compared != 1 || rep.Synthetic != 1 {
		t.Fatalf("clean synthetic endpoint: %v %s", err, rep)
	}
	if rep := oracle.Run(context.Background(), r, oracle.Options{Now: w.now, RequireReal: true}); !rep.Failed() {
		t.Fatal("RequireReal must fail when only synthetic endpoints exist")
	}
}

func TestEmptyRegistryFailsClosed(t *testing.T) {
	rep := oracle.Run(context.Background(), &oracle.Registry{}, oracle.Options{})
	if !rep.Has(oracle.KindEmpty) || rep.Compared != 0 {
		t.Fatalf("an empty registry must fail: %s", rep)
	}
	if oracle.Run(context.Background(), &oracle.Registry{}, oracle.Options{AllowEmpty: true}).Failed() {
		t.Fatal("AllowEmpty is the self-test escape and must pass")
	}
}

func TestRegistrationWithoutFixtureFailsTheRun(t *testing.T) {
	w, r := newWorld(""), &oracle.Registry{}
	_ = r.Register(w.endpoint("ok"))
	if err := r.Register(oracle.Endpoint{Name: "nofixture", Do: w.do}); err == nil {
		t.Fatal("registration without a fixture must be refused")
	}
	if rep := oracle.Run(context.Background(), r, opts(w)); !rep.Has(oracle.KindFixture) {
		t.Fatalf("the run must fail even when the caller ignored the error: %s", rep)
	}
}

// TestRepeatedRunsCompareAfresh: a registry run twice (as -count=3 does) re-establishes the before state each time, so a leak that appears
// between runs is still caught.
func TestRepeatedRunsCompareAfresh(t *testing.T) {
	w, r := newWorld(""), &oracle.Registry{}
	if err := r.Register(w.endpoint("clean")); err != nil {
		t.Fatal(err)
	}
	if rep := oracle.Run(context.Background(), r, opts(w)); rep.Failed() {
		t.Fatal(rep)
	}
	w.leak = "count"
	if rep := oracle.Run(context.Background(), r, opts(w)); !rep.Has(oracle.KindCount) {
		t.Fatalf("second run missed the leak: %s", rep)
	}
}
