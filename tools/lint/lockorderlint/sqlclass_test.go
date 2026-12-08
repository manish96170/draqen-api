package main

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

func TestClassify(t *testing.T) {
	for sql, want := range map[string]syncid.Class{
		"SELECT ops.next_sync_id($1::int)":                           syncid.ClassSync,
		"select  OPS . NEXT_SYNC_ID (1)":                             syncid.ClassSync,
		`SELECT "ops"."next_sync_id"(1)`:                             syncid.ClassSync,
		"SELECT audit.write($1, $2)":                                 syncid.ClassAudit,
		"SELECT audit . write($1)":                                   syncid.ClassAudit,
		`SELECT "audit"."write"($1)`:                                 syncid.ClassAudit,
		"UPDATE audit_chain_heads SET last_seq = last_seq + 1":       syncid.ClassAudit,
		"UPDATE team_counters SET next_number = next_number + $2":    syncid.ClassTeamCounter,
		`UPDATE "public"."team_counters" SET next_number = 1`:        syncid.ClassTeamCounter,
		"UPDATE issues SET title = $1 WHERE id = $2":                 syncid.ClassIssueRow,
		`UPDATE "issues" SET title = $1`:                             syncid.ClassIssueRow,
		"SELECT id FROM issues WHERE id = $1 FOR UPDATE":             syncid.ClassIssueRow,
		"INSERT INTO issues (id) VALUES ($1)":                        syncid.ClassIssueRow,
		"UPDATE workspaces SET roles_epoch = roles_epoch + 1":        syncid.ClassEpoch,
		"UPDATE workspaces SET authz_version = authz_version + 1":    syncid.ClassEpoch,
		"UPDATE workspace_members SET authz_epoch = authz_epoch + 1": syncid.ClassEpoch,
		"SELECT s.roles_epoch, s.authz_epoch FROM workspaces s":      syncid.ClassNone,
		"UPDATE workspaces SET name = $1 WHERE authz_version = $2":   syncid.ClassDomain,
		"SELECT 1 FROM statuses WHERE id = $1 FOR KEY SHARE":         syncid.ClassStatus,
		"SELECT 1 FROM statuses WHERE id = $1":                       syncid.ClassNone,
		"SELECT * FROM config_drafts WHERE id = $1 FOR UPDATE":       syncid.ClassConfig,
		"INSERT INTO outbox (id) VALUES ($1)":                        syncid.ClassInsertAfter,
		"INSERT INTO change_log (id) VALUES ($1)":                    syncid.ClassInsertAfter,
		"INSERT INTO issue_events (id) VALUES ($1)":                  syncid.ClassInsertAfter,
		"UPDATE outbox SET sent = true":                              syncid.ClassDomain,
		"SELECT * FROM issues":                                       syncid.ClassNone,
		"SELECT 1":                                                   syncid.ClassNone,
		"UPDATE comments SET body = 'x'":                             syncid.ClassDomain,
		"UPDATE consumer_inbox SET processed_at = now()":             syncid.ClassConsumer,
		"UPDATE notifications_read SET read_at = now()":              syncid.ClassPrivate,
		"UPDATE notification_snoozes SET until = now()":              syncid.ClassPrivate,
		"-- team_counters\nSELECT 1 /* issues FOR UPDATE */":         syncid.ClassNone,
		"INSERT INTO outbox(type) VALUES ('team_counters')":          syncid.ClassInsertAfter,
		"SELECT $$ UPDATE issues $$":                                 syncid.ClassNone,
		"SELECT outcome FROM ops.limiter_merge($1::uuid, $2::jsonb)": syncid.ClassLimiter,
		"SELECT ops.limiter_add_usage($1, $2)":                       syncid.ClassLimiter,
		`SELECT "ops"."limiter_merge" (1, 2)`:                        syncid.ClassLimiter,
		"SELECT * FROM ops.limiter_merge_bucket(1, 2)":               syncid.ClassNone,
	} {
		info := classify(sql)
		if info.unknown || len(info.classes) == 0 || info.classes[len(info.classes)-1] != want {
			t.Errorf("%q: got %v (unknown %v) want %v", sql, info.classes, info.unknown, want)
		}
	}
}

func TestClassifyRefusals(t *testing.T) {
	for _, sql := range []string{"LOCK TABLE issues", "CALL p()", "DO $$ begin end $$", "EXECUTE stmt", "ALTER TABLE issues ADD c int"} {
		if !classify(sql).unknown {
			t.Errorf("%q must be unclassified (fail closed)", sql)
		}
	}
	if got := classify("INSERT INTO outbox (id) SELECT id FROM issues FOR UPDATE").classes; len(got) != 2 || got[0] != syncid.ClassInsertAfter || got[1] != syncid.ClassIssueRow {
		t.Errorf("a locking read inside an insert: %v", got)
	}
}
