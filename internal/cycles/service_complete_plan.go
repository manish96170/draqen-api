package cycles

import (
	"github.com/google/uuid"
)

func fieldErr(path, code, msg string) *FieldError {
	return &FieldError{Path: path, Code: code, Message: msg}
}

// checkInput validates the actions of a completion request (422 validation_failed for an unknown action).
func checkInput(in CompleteInput) error {
	if !in.DefaultAction.Valid() {
		return fieldErr("default_action", "invalid", "default_action is rollover, backlog or keep.")
	}
	for id, a := range in.Overrides {
		if !a.Valid() {
			return fieldErr("overrides", "invalid", "Unknown action for issue "+id.String()+".")
		}
	}
	return nil
}

// checkOverrides refuses an override that names an issue that is not an unfinished issue of the cycle (validation_failed).
func checkOverrides(in CompleteInput, un []UnfinishedIssue) error {
	known := make(map[uuid.UUID]bool, len(un))
	for _, u := range un {
		known[u.ID] = true
	}
	for id := range in.Overrides {
		if !known[id] {
			return fieldErr("overrides", "unknown_issue", "Issue "+id.String()+" is not an unfinished issue of the cycle.")
		}
	}
	return nil
}

// plan gives each unfinished issue exactly one action: its override, else the default; a rollover without a target becomes backlog (RULE-9).
func plan(in CompleteInput, un []UnfinishedIssue, target uuid.UUID) []CompletionItem {
	items := make([]CompletionItem, 0, len(un))
	for _, u := range un {
		a, ok := in.Overrides[u.ID]
		if !ok {
			a = in.DefaultAction
		}
		it := CompletionItem{IssueID: u.ID, PrevStatus: u.StatusID, Action: a}
		switch {
		case a == ActionRollover && target == uuid.Nil:
			it.Action = ActionBacklog
		case a == ActionRollover:
			it.To = target
		}
		items = append(items, it)
	}
	return items
}

func wantsRollover(in CompleteInput, un []UnfinishedIssue) bool {
	if in.DefaultAction == ActionRollover && len(un) > 0 {
		return true
	}
	for _, a := range in.Overrides {
		if a == ActionRollover {
			return true
		}
	}
	return false
}

func summaryOf(c Cycle, rolled, backlog, kept int) Summary {
	n := c.Counters
	return Summary{V: 1, Completed: n.Completed, RolledOver: rolled, MovedToBacklog: backlog, Kept: kept,
		ScopeAdded: n.ScopeAdded, ScopeRemoved: n.ScopeRemoved, Velocity: n.CompletedEstimate}
}
