package partitions

import (
	"errors"
	"testing"
	"time"
)

func TestParseAutoDropDefaultsOnAndFailsClosed(t *testing.T) {
	for raw, want := range map[string]bool{"": true, "on": true, " ON ": true, "off": false, "Off": false} {
		if got, err := ParseAutoDrop(raw); err != nil || got != want {
			t.Errorf("%q = %v %v", raw, got, err)
		}
	}
	for _, raw := range []string{"yes", "0", "false", "of"} {
		if got, err := ParseAutoDrop(raw); got || !errors.Is(err, ErrBadAutoDrop) {
			t.Errorf("%q = %v %v, want closed", raw, got, err)
		}
	}
}

func TestRetentionDaysFixedForSAndMRefusesTheRest(t *testing.T) {
	for tbl, want := range map[string]int{"outbox": 7, "consumer_inbox": 2, "change_log": 30, "sync_log": 30} {
		if d, err := RetentionDays(tbl, ClassS); err != nil || d != want {
			t.Errorf("%s = %d %v", tbl, d, err)
		}
	}
	if d, err := RetentionDays("rule_runs", ClassM); err != nil || d != 90 {
		t.Errorf("M = %d %v", d, err)
	}
	for _, c := range []struct {
		t string
		c Class
	}{{"audit_log", ClassL}, {"unknown_s", ClassS}, {"outbox", ClassL}} {
		if _, err := RetentionDays(c.t, c.c); !errors.Is(err, ErrNoRetention) {
			t.Errorf("%s %s: %v, want no retention", c.t, c.c, err)
		}
	}
}

func TestDroppableIsExactlyRangeToAtMostNowMinusRetention(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	cut := time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC)
	if !Droppable(cut, now, 7) || Droppable(cut.Add(time.Nanosecond), now, 7) || Droppable(now, now, 7) {
		t.Fatal("boundary wrong")
	}
}

func TestAutoDropEnvNameIsStable(t *testing.T) {
	if EnvAutoDrop != "DRAQEN_PARTITION_AUTODROP" {
		t.Fatal(EnvAutoDrop)
	}
}
