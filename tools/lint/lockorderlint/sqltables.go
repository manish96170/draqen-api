package main

import (
	"strings"

	"github.com/manish96170/draqen-api/internal/platform/syncid"
)

// tableClass maps a written or locked table to its class. Reads that take no row lock never reach it.
func tableClass(name string, insert bool) syncid.Class {
	switch name {
	case "config_drafts", "config_epochs", "config_versions":
		return syncid.ClassConfig
	case "statuses", "workflows":
		return syncid.ClassStatus
	case "team_counters":
		return syncid.ClassTeamCounter
	case "issues":
		return syncid.ClassIssueRow
	case "audit_chain_heads", "audit_log":
		return syncid.ClassAudit
	case "usage_counters", "consumer_inbox":
		return syncid.ClassConsumer
	case "notifications_read", "notifications_unread":
		return syncid.ClassPrivate
	case "outbox", "change_log", "issue_events", "issue_text_versions":
		if insert {
			return syncid.ClassInsertAfter
		}
	}
	if strings.Contains(name, "snooze") {
		return syncid.ClassPrivate
	}
	return syncid.ClassDomain
}
