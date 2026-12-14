package validate

import (
	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

func defaultable(cat string) bool { return cat == "triage" || cat == "backlog" || cat == "unstarted" }

// checkStatuses is RULE-1 and RULE-2: 1..30 statuses, exactly one default of a default category, at least one completed and one canceled status,
// and a duplicate target that is canceled.
func checkStatuses(c *collector, d draft.Doc) {
	if len(d.Statuses) > draft.MaxStatuses {
		c.err(CodeTooManyStatuses, "/statuses", map[string]any{"count": len(d.Statuses), "max": draft.MaxStatuses})
	}
	var defaults, completed, canceled int
	for i, s := range d.Statuses {
		p := "/statuses/" + itoa(i)
		switch s.Category {
		case "completed":
			completed++
		case "canceled":
			canceled++
		}
		if s.IsDefault {
			defaults++
			if !defaultable(s.Category) {
				c.err(CodeDefaultCategory, p+"/is_default", map[string]any{"category": s.Category})
			}
		}
		if s.SystemKey == "duplicate" && s.Category != "canceled" {
			c.err(CodeDuplicateNotCancel, p+"/system_key", map[string]any{"category": s.Category})
		}
	}
	switch {
	case defaults == 0:
		c.err(CodeNoDefault, "/statuses", nil)
	case defaults > 1:
		c.err(CodeOneDefault, "/statuses", map[string]any{"count": defaults})
	}
	if completed == 0 {
		c.err(CodeNoCompleted, "/statuses", nil)
	}
	if canceled == 0 {
		c.err(CodeNoCanceled, "/statuses", nil)
	}
}

// checkEdges: both endpoints of an edge are statuses of the draft (the DB trigger check_transition_workflow, caught early).
func checkEdges(c *collector, d draft.Doc) {
	known := map[string]bool{}
	for _, s := range d.Statuses {
		known[s.ID.String()] = true
	}
	for i, t := range d.Transitions {
		p := "/transitions/" + itoa(i)
		if t.FromStatusID != nil && !known[t.FromStatusID.String()] {
			c.err(CodeEndpointUnknown, p+"/from_status_id", map[string]any{"status_id": t.FromStatusID.String()})
		}
		if !known[t.ToStatusID.String()] {
			c.err(CodeEndpointUnknown, p+"/to_status_id", map[string]any{"status_id": t.ToStatusID.String()})
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
