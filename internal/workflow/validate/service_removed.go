package validate

import (
	"github.com/google/uuid"
)

// checkRemoved judges the statuses the draft removes from the live workflow. A removal that carries a completed plan (draft.Deletions) was
// remapped by the deletion job and is fine. Without a plan, issues in the status are workflow.unmapped_issues and rules, views and similar
// that point at it are workflow.deleted_status_referenced (RULE-31, 32).
func checkRemoved(c *collector, in Input) {
	if in.Live == nil {
		return
	}
	have := map[uuid.UUID]bool{}
	for _, s := range in.Draft.Statuses {
		have[s.ID] = true
	}
	planned := map[uuid.UUID]bool{}
	for _, d := range in.Draft.Deletions {
		planned[d.StatusID] = true
	}
	for i, s := range in.Live.Statuses {
		if have[s.ID] || planned[s.ID] {
			continue
		}
		p := "/statuses/removed/" + itoa(i)
		n, okI := in.Facts.IssueCount[s.ID]
		m, okR := in.Facts.References[s.ID]
		if !okI || !okR {
			c.internal("issue or reference count of removed status %s not supplied", s.ID)
			continue
		}
		if n > 0 {
			c.err(CodeUnmappedIssues, p, map[string]any{"status_id": s.ID.String(), "issues": n})
		}
		if m > 0 {
			c.err(CodeDeletedReferenced, p, map[string]any{"status_id": s.ID.String(), "references": m})
		}
	}
}
