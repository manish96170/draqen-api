package syncid

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

func TestViolates(t *testing.T) {
	for _, c := range []struct {
		prev, next Class
		want       bool
	}{
		{ClassSync, ClassNone, true}, {ClassSync, ClassAudit, true}, {ClassSync, ClassSync, true}, {ClassSync, ClassInsertAfter, false},
		{ClassAudit, ClassSync, false}, {ClassAudit, ClassIssueRow, true}, {ClassIssueRow, ClassTeamCounter, true},
		{ClassTeamCounter, ClassIssueRow, false}, {ClassIssueRow, ClassIssueRow, false}, {ClassEpoch, ClassAudit, true},
		{ClassConfig, ClassTeamCounter, true}, {ClassIssueRow, ClassConfig, true}, {ClassConfig, ClassStatus, false},
		{ClassConsumer, ClassSync, true}, {ClassIssueRow, ClassConsumer, true}, {ClassConsumer, ClassConfig, false},
		{ClassLimiter, ClassAudit, true}, {ClassLimiter, ClassEpoch, true}, {ClassLimiter, ClassIssueRow, true}, {ClassAudit, ClassLimiter, false},
		{ClassEpoch, ClassLimiter, false}, {ClassLimiter, ClassSync, false}, {ClassSync, ClassLimiter, true}, {ClassLimiter, ClassInsertAfter, false}, {ClassNone, ClassLimiter, false},
		{ClassPrivate, ClassSync, true}, {ClassSync, ClassPrivate, true}, {ClassPrivate, ClassAudit, false}, {ClassNone, ClassSync, false},
	} {
		if got := Violates(c.prev, c.next); got != c.want {
			t.Errorf("%v then %v: got %v want %v", c.prev, c.next, got, c.want)
		}
	}
	if ClassAudit.Step() != 6 || ClassSync.Step() != 8 || ClassTeamCounter.Step() != 3 || ClassConsumer.Step() != 0 {
		t.Error("steps differ from the data-model/02 3.1 table")
	}
}

// The Go bound is the SQL bound: ops.next_sync_id refuses n above the same number (U80 M02).
func TestMaxRangeMatchesMigration(t *testing.T) {
	b, err := os.ReadFile("../../../db/migrations/platform/20260101000100_events_sync_audit.sql")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`n IS NULL OR n < 1 OR n > (\d+)`).FindSubmatch(b)
	if m == nil {
		t.Fatal("limit of ops.next_sync_id not found in the migration")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != MaxRange {
		t.Fatalf("SQL limit %d, MaxRange %d", n, MaxRange)
	}
}
