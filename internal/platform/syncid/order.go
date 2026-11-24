package syncid

import (
	"regexp"
	"strings"
)

// Class is the lock-order step of a statement (data-model/02 3.1, DEC-2). Steps only go up inside one transaction; ClassSync is last.
type Class int

const (
	ClassNone        Class = iota // reads and plain inserts that take no lock of steps 1 to 8
	ClassConfig                   // step 1: config_drafts, config_epochs
	ClassStatus                   // step 2: statuses and workflows, FOR KEY SHARE or stronger
	ClassTeamCounter              // step 3: team_counters
	ClassIssueRow                 // step 4: issues rows locked or written
	ClassDomain                   // step 5: other domain rows; not recognisable from SQL text, kept so Step matches the table
	ClassAudit                    // step 6: audit.write
	ClassEpoch                    // step 7: roles_epoch and authz_epoch bumps
	ClassSync                     // step 8: ops.next_sync_id, last statement of the transaction
)

var names = [...]string{"none", "config", "status", "team_counters", "issue-row", "domain", "audit.write", "epoch-bump", "next_sync_id"}

func (c Class) String() string {
	if c < 0 || int(c) >= len(names) {
		return "unknown"
	}
	return names[c]
}

// Step is the row of the lock-order table (0 for ClassNone).
func (c Class) Step() int { return int(c) }

// AllowedAfterSync: after the allocation only inserts into history, outbox and change_log may follow (02 3.1 step 8).
func AllowedAfterSync(c Class) bool { return c == ClassNone }

// Violates reports whether a statement of class next may not follow a statement of class prev in one transaction.
func Violates(prev, next Class) bool { return prev == ClassSync && !AllowedAfterSync(next) }

var (
	spaceRE  = regexp.MustCompile(`\s+`)
	lockRE   = regexp.MustCompile(`\b(insert into|update|delete from|for (no key )?update|for (key )?share)\b`)
	strongRE = regexp.MustCompile(`\bfor (no key )?update\b|\b(insert into|update|delete from)\b`)
	issueRE  = regexp.MustCompile(`\b(from|join|into|update|only)\s+(public\.)?issues\b`)
	statusRE = regexp.MustCompile(`\b(from|join|into|update)\s+(public\.)?(statuses|workflows)\b`)
	epochRE  = regexp.MustCompile(`\b(roles_epoch|authz_epoch)\b`)
)

// Classify returns the highest lock-order class a SQL text can reach. It is a conservative text classifier for constant statements;
// a statement the caller cannot make constant is the lint's problem (it is refused after the allocation), not Classify's.
func Classify(sql string) Class {
	s := spaceRE.ReplaceAllString(strings.ToLower(sql), " ")
	locks := lockRE.MatchString(s)
	switch {
	case strings.Contains(s, "next_sync_id"):
		return ClassSync
	case epochRE.MatchString(s) && strongRE.MatchString(s):
		return ClassEpoch
	case strings.Contains(s, "audit.write"):
		return ClassAudit
	case issueRE.MatchString(s) && locks:
		return ClassIssueRow
	case strings.Contains(s, "team_counters"):
		return ClassTeamCounter
	case statusRE.MatchString(s) && locks:
		return ClassStatus
	case strings.Contains(s, "config_drafts") || strings.Contains(s, "config_epochs"):
		return ClassConfig
	}
	return ClassNone
}
