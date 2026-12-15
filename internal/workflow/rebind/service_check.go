package rebind

import (
	"sort"

	"github.com/google/uuid"
)

// Used is a live status of the old workflow that holds issues of the (team, type).
type Used struct {
	StatusID uuid.UUID
	Count    int
}

// Missing is one entry of required_mapping of the 409 workflow.unmapped_issues body.
type Missing struct {
	IssueTypeID  uuid.UUID `json:"issue_type_id"`
	FromStatusID uuid.UUID `json:"from_status_id"`
	IssueCount   int       `json:"issue_count"`
}

// Unmapped lists, for every status that holds issues, the entries the mapping does not cover (RULE-29). An entry is covered when a pair names
// the status as its source and its target is a live status of the new workflow (targets). A pair to a foreign or deleted status does not
// cover; the result is sorted by status id so the body is stable.
func Unmapped(typ uuid.UUID, used []Used, mapping []Pair, targets map[uuid.UUID]bool) []Missing {
	covered := map[uuid.UUID]bool{}
	for _, p := range mapping {
		if targets[p.To] {
			covered[p.From] = true
		}
	}
	var out []Missing
	for _, u := range used {
		if u.Count > 0 && !covered[u.StatusID] {
			out = append(out, Missing{IssueTypeID: typ, FromStatusID: u.StatusID, IssueCount: u.Count})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FromStatusID.String() < out[j].FromStatusID.String() })
	return out
}

// Lookup turns a mapping into from->to, the first pair of a source wins; it is what the job applies.
func Lookup(mapping []Pair) map[uuid.UUID]uuid.UUID {
	m := make(map[uuid.UUID]uuid.UUID, len(mapping))
	for _, p := range mapping {
		if _, dup := m[p.From]; !dup {
			m[p.From] = p.To
		}
	}
	return m
}
