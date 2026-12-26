package filter

import (
	"fmt"
	"sort"
)

// Column maps of the issue registry (02 6.1). The only identifiers that reach SQL text come from these tables, keyed by registry keys;
// a user supplied key is rejected by Validate before it gets here.
var issueCols = map[string]string{
	"id": "i.id", "number": "i.number", "title": "i.title", "description": "i.description_text", "priority": "i.priority",
	"estimate": "i.estimate_points", "due_date": "i.due_date", "start_date": "i.start_date", "created_at": "i.created_at",
	"updated_at": "i.updated_at", "started_at": "i.started_at", "completed_at": "i.completed_at", "canceled_at": "i.canceled_at",
	"archived_at": "i.archived_at", "origin": "i.origin", "origin_source": "i.origin_source", "triage_state": "i.triage_state",
	"visibility": "i.visibility", "channel": "i.channel",
	"state": "i.status_id", "team": "i.team_id", "creator": "i.created_by_id", "reporter": "i.reporter_id", "parent": "i.parent_id",
	"project": "i.project_id", "milestone": "i.milestone_id", "cycle": "i.cycle_id", "issue_type": "i.issue_type_id",
	"customer": "i.customer_id", "import_job": "i.import_job_id", "resolution": "i.resolution_id", "security_level": "i.security_level_id",
}

// supportCols live on issue_support (DEC-4): a scalar subquery with its own constant workspace bind (S8 note 0b). A missing row reads
// as the column default (second element).
var supportCols = map[string][2]string{
	"has_sla": {"has_sla", "false"}, "sla_state": {"sla_state", "'none'"}, "sla_due": {"sla_next_due_at", "NULL"},
	"last_customer_reply_at": {"last_customer_reply_at", "NULL"}, "demand.request_count": {"demand_request_count", "0"},
	"demand.customer_count": {"demand_customer_count", "0"},
}

// manyRel is the join table of an issue to a to-many relation; fk is the column that names the related row.
type manyRel struct{ table, fk string }

var issueMany = map[string]manyRel{
	"assignee": {"issue_assignees", "user_id"}, "assignees": {"issue_assignees", "user_id"}, "labels": {"issue_labels", "label_id"},
}

// colRef is how one registry key reads in SQL: a column or scalar expression, or a to-many relation table.
type colRef struct {
	expr string
	many *manyRel
}

func (m *emitter) column(fd Field) (colRef, error) {
	if x, ok := issueCols[fd.Key]; ok {
		return colRef{expr: x}, nil
	}
	if x, ok := supportCols[fd.Key]; ok {
		return colRef{expr: "COALESCE((SELECT s." + x[0] + " FROM issue_support s WHERE s.workspace_id = " + m.wsArg() +
			" AND s.issue_id = i.id), " + x[1] + ")"}, nil
	}
	if r, ok := issueMany[fd.Key]; ok {
		return colRef{many: &r}, nil
	}
	return colRef{}, fmt.Errorf("%w: %s", ErrNotCompilable, fd.Key)
}

func (m *emitter) wsArg() string { return m.b.Arg(m.cc.WorkspaceID.String()) + "::uuid" }

// existsOver is the EXISTS subquery of a to-many relation. The workspace is a bind value of its own, never only the correlated
// i.workspace_id (S8 note 0b).
func (m *emitter) existsOver(r *manyRel, pred string) string {
	m.nExists++
	out := "EXISTS (SELECT 1 FROM " + r.table + " r WHERE r.workspace_id = " + m.wsArg() + " AND r.issue_id = i.id"
	if pred != "" {
		out += " AND " + pred
	}
	return out + ")"
}

// planKeys puts the keys the ordering indexes start with first (F07 8.2.3 rule 1), the others after, each group sorted.
func planKeys(f map[string]any) []string {
	ks := sortedKeys(f)
	sort.SliceStable(ks, func(i, j int) bool { return constraintKeys[ks[i]] && !constraintKeys[ks[j]] })
	return ks
}
