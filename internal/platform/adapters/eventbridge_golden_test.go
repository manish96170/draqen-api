package adapters

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type goldenSchedule struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
	Input      string `json:"input"`
}

// featureOwned lists tick names of F27 6.4 whose handler is built by a feature unit and is not registered yet. A name that is neither registered
// by the platform nor listed here fails the test, so a typo in deploy/cdk/lib/config/ticks.ts cannot ship. Remove a name when its feature registers it.
var featureOwned = map[string]bool{
	"tick-sla": true, "tick-rule-delays": true, "tick-rule-schedules": true, "tick-snooze": true, "tick-expiry-security": true,
	"tick-expiry-content": true, "tick-webhook-retries": true, "tick-health": true, "tick-integrations-imap": true, "tick-reports": true,
	"tick-views": true, "tick-sync": true, "tick-integrations-health": true, "tick-synthetic": true, "system.idempotency_purge": true,
	"tick-digest": true, "tick-cycles": true, "tick-audit-anchor": true, "system.daily": true, "tick-retention": true, "system.partitions": true,
	"system.retention": true, "system.change_log_purge": true, "notifications.purge": true, "usage.rollover": true, "usage.storage_recompute": true,
	"notifications.reconcile_counters": true, "issues.reconcile_rollups": true, "license.verify": true, "issues.purge_trash": true,
	"issues.expire_drafts": true, "issues.thin_text_versions": true,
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
