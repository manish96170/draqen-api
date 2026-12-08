package syncid

// Class is the lock-order class of a statement (data-model/02 3.1, DEC-2). Classes 1 to 8 are the ordered steps of the table; steps only
// go up inside one transaction and ClassSync is last. ClassNone is a read or a statement that takes none of the locks.
type Class int

const (
	ClassNone        Class = iota
	ClassConfig            // step 1: config_drafts, config_epochs, config_versions (written under the draft lock)
	ClassStatus            // step 2: statuses and workflows, FOR KEY SHARE or stronger
	ClassTeamCounter       // step 3: team_counters
	ClassIssueRow          // step 4: issues rows locked or written
	ClassDomain            // step 5: other domain rows
	ClassAudit             // step 6: audit.write and audit_chain_heads
	ClassEpoch             // step 7: roles_epoch, authz_epoch and authz_version bumps
	ClassSync              // step 8: ops.next_sync_id, last locking statement of the transaction
	ClassInsertAfter       // inserts into history, outbox and change_log: the only statements allowed after step 8
	ClassConsumer          // usage_counters, consumer_inbox: their own transactions, never combined with steps 3 to 8
	ClassPrivate           // user-private state (read, unread, snooze): per-user cursor, never combined with the workspace sync id
	ClassLimiter           // ops.limiter_merge, ops.limiter_add_usage: after steps 1 to 7, before step 8 (it locks bucket rows no other statement locks)
)

var names = [...]string{"none", "config", "status", "team_counters", "issue-row", "domain", "audit.write", "epoch-bump", "next_sync_id",
	"history-outbox-change_log insert", "consumer", "private-state", "limiter"}

func (c Class) String() string {
	if c < 0 || int(c) >= len(names) {
		return "unknown"
	}
	return names[c]
}

// Step is the row of the lock-order table (0 for a class outside it).
func (c Class) Step() int {
	if c >= ClassConfig && c <= ClassSync {
		return int(c)
	}
	return 0
}

// Violates reports whether a statement of class next may not follow one of class prev in the same transaction.
func Violates(prev, next Class) bool {
	ps, ns := prev.Step(), next.Step()
	switch {
	case prev == ClassSync:
		return next != ClassInsertAfter
	case ps > 0 && ns > 0 && ns < ps:
		return true
	case prev == ClassLimiter && ns >= 1 && ns <= 7:
		return true
	case (prev == ClassConfig && (ns == 3 || ns == 4)) || (next == ClassConfig && (ps == 3 || ps == 4)):
		return true
	case prev == ClassConsumer || next == ClassConsumer:
		return ps >= 3 || ns >= 3
	case prev == ClassPrivate || next == ClassPrivate:
		return ps == 8 || ns == 8
	}
	return false
}
