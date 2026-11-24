package syncid

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

func TestClassify(t *testing.T) {
	for sql, want := range map[string]Class{
		"SELECT ops.next_sync_id($1::int)":                           ClassSync,
		"select  OPS.NEXT_SYNC_ID(1)":                                ClassSync,
		"SELECT audit.write($1, $2)":                                 ClassAudit,
		"UPDATE team_counters SET next_number = next_number + $2":    ClassTeamCounter,
		"UPDATE issues SET title = $1 WHERE id = $2":                 ClassIssueRow,
		"SELECT id FROM issues WHERE id = $1 FOR UPDATE":             ClassIssueRow,
		"INSERT INTO issues (id) VALUES ($1)":                        ClassIssueRow,
		"UPDATE workspaces SET roles_epoch = roles_epoch + 1":        ClassEpoch,
		"UPDATE workspace_members SET authz_epoch = authz_epoch + 1": ClassEpoch,
		"SELECT s.roles_epoch, s.authz_epoch FROM workspaces s":      ClassNone,
		"SELECT 1 FROM statuses WHERE id = $1 FOR KEY SHARE":         ClassStatus,
		"SELECT 1 FROM statuses WHERE id = $1":                       ClassNone,
		"SELECT * FROM config_drafts WHERE id = $1 FOR UPDATE":       ClassConfig,
		"INSERT INTO outbox (id) VALUES ($1)":                        ClassNone,
		"INSERT INTO change_log (id) VALUES ($1)":                    ClassNone,
		"SELECT * FROM issues":                                       ClassNone,
		"UPDATE issue_stats SET n = 1":                               ClassNone,
		"SELECT audit.write($1)\n,\tops.next_sync_id(1)":             ClassSync,
	} {
		if got := Classify(sql); got != want {
			t.Errorf("%q: got %v want %v", sql, got, want)
		}
	}
}

func TestViolates(t *testing.T) {
	for c := ClassNone; c <= ClassSync; c++ {
		if got, want := Violates(ClassSync, c), c != ClassNone; got != want {
			t.Errorf("after sync, %v: %v", c, got)
		}
		if Violates(ClassAudit, c) || Violates(ClassNone, c) {
			t.Errorf("only the allocation constrains what follows (%v)", c)
		}
	}
	if ClassAudit.Step() != 6 || ClassSync.Step() != 8 || ClassTeamCounter.Step() != 3 {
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
