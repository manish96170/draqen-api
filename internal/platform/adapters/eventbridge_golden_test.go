package adapters

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type goldenSchedule struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
	Input      string `json:"input"`
}

// featureOwned (testdata/ticks/feature_owned.json) lists tick names of F27 6.4 whose handler is built by a feature unit and is not registered yet,
// each with the document that defines it. A name that is neither registered by the platform nor listed there fails the test, so a typo in
// deploy/cdk/lib/config/ticks.ts cannot ship. Remove a name when its feature registers it.

func loadFeatureOwned(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "ticks", "feature_owned.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct{ Name, Source string }
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	md, err := os.ReadFile(filepath.Join("..", "..", "..", "catalogs-snapshot", "events.md"))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, r := range rows {
		if m[r.Name] {
			t.Fatalf("%s listed twice", r.Name)
		}
		m[r.Name] = true
		if !strings.HasPrefix(r.Name, "tick-") || strings.Contains(r.Name, ".") {
			t.Fatalf("%s: only tick-* names may be listed, job kinds are not ticks", r.Name)
		}
		switch {
		case strings.HasPrefix(r.Source, "events.md"):
			// verified automatically: the name occurs literally in the vendored catalogue
			if !strings.Contains(string(md), "`"+r.Name+"`") {
				t.Fatalf("%s claims events.md but is not in it", r.Name)
			}
		case strings.HasPrefix(r.Source, "F27 6.4"):
			// only documented: the F27 doc is not vendored here, a docs-sync step by lane A checks the anchor
		default:
			t.Fatalf("%s has no recognised source %q", r.Name, r.Source)
		}
	}
	return m
}

// platformTicks are registered by this repository today (internal/platform/scheduler ticks_platform.go, F00).
var platformTicks = map[string]bool{"tick-outbox": true, "tick-jobs": true}

// TestCDKScheduleGolden reads the golden file that deploy/cdk jest verifies against the synthesized schedules, so the CDK payloads and the Go
// parser cannot drift: every payload must parse, name one schedule, and list only known ticks, each once.
func TestCDKScheduleGolden(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "ticks", "schedules.json"))
	if err != nil {
		t.Fatal(err)
	}
	var gs []goldenSchedule
	if err := json.Unmarshal(raw, &gs); err != nil || len(gs) != 8 {
		t.Fatalf("%v, %d schedules", err, len(gs))
	}
	featureOwned := loadFeatureOwned(t)
	seen := map[string]bool{}
	f := newFake()
	var events []TickEvent
	for _, g := range gs {
		var e TickEvent
		if err := json.Unmarshal([]byte(g.Input), &e); err != nil || e.Schedule != g.Name {
			t.Fatalf("%s: %v %q", g.Name, err, e.Schedule)
		}
		e.Due = "2026-12-05T10:00:00Z" // the scheduler fills <aws.scheduler.scheduled-time>
		names, _, err := ParseTicks(e)
		if err != nil {
			t.Fatalf("%s: %v", g.Name, err)
		}
		for _, n := range names {
			if !strings.HasPrefix(n, "tick-") || strings.Contains(n, ".") {
				t.Fatalf("%s: %q is not a tick-* name (job kinds do not travel in ticks)", g.Name, n)
			}
			if seen[n] {
				t.Fatalf("tick %s in two schedules", n)
			}
			seen[n] = true
			f.known[n] = nil
			if !platformTicks[n] && !featureOwned[n] {
				t.Fatalf("tick %q is neither registered nor on the feature-owned list", n)
			}
		}
		events = append(events, e)
	}
	for _, e := range events {
		if _, err := TickHandler(f)(context.Background(), e); err != nil {
			t.Fatalf("%s: %v", e.Schedule, err)
		}
	}
	if len(f.ran) != len(seen) {
		t.Fatalf("ran %d of %d ticks", len(f.ran), len(seen))
	}
}
