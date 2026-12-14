package validate

import (
	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
	"github.com/manish96170/draqen-api/internal/workflow/engine"
)

// Snapshot builds the engine read model of a draft: live statuses and the enabled edges only, exactly what engine.PgRepo.Load builds from the
// tables after a publish (RULE-9: a disabled edge is not loaded). The ACL is left out: reachability ignores who may move.
func Snapshot(d draft.Doc) *engine.Snapshot {
	sts := make([]*engine.Status, 0, len(d.Statuses))
	for _, s := range d.Statuses {
		sts = append(sts, &engine.Status{ID: s.ID, Category: s.Category, SystemKey: s.SystemKey, IsDefault: s.IsDefault, SortKey: s.SortKey})
	}
	var edges []*engine.Edge
	for _, t := range d.Transitions {
		if t.IsEnabled {
			edges = append(edges, &engine.Edge{ID: t.ID, From: t.FromStatusID, To: t.ToStatusID, Restricted: t.AccessMode == "restricted"})
		}
	}
	return engine.NewSnapshot(uuid.Nil, 0, sts, edges)
}

// Unreachable lists the statuses that no strict-mode path from the default status reaches (RULE-12). A wildcard edge (NULL,to) makes `to`
// reachable from anywhere. With no default status nothing can be judged and the result is empty (no_default_status reports it).
func Unreachable(s *engine.Snapshot) []uuid.UUID {
	def := s.Default()
	if def == nil {
		return nil
	}
	seen := map[uuid.UUID]bool{def.ID: true}
	queue := []uuid.UUID{def.ID}
	for len(queue) > 0 {
		from := queue[0]
		queue = queue[1:]
		for _, to := range s.Statuses {
			if !seen[to.ID] && (s.Exact(from, to.ID) != nil || s.Wildcard(to.ID) != nil) {
				seen[to.ID] = true
				queue = append(queue, to.ID)
			}
		}
	}
	var out []uuid.UUID
	for _, st := range s.Statuses {
		if !seen[st.ID] {
			out = append(out, st.ID)
		}
	}
	return out
}

// checkReach runs per team that uses the workflow in strict mode; free teams need no edges. The result is identical for every strict team, so
// the findings are reported once with the team ids as a parameter.
func checkReach(c *collector, d draft.Doc, f Facts) {
	if f.Teams == nil {
		c.err(CodeFactsMissing, "/teams", map[string]any{"fact": "teams"})
		return
	}
	var strict []string
	for _, t := range f.Teams {
		if t.Mode == ModeStrict {
			strict = append(strict, t.TeamID.String())
		}
	}
	if len(strict) == 0 {
		return
	}
	snap := Snapshot(d)
	enabled := 0
	for _, t := range d.Transitions {
		if t.IsEnabled {
			enabled++
		}
	}
	if enabled == 0 {
		c.err(CodeStrictNoTransition, "/transitions", map[string]any{"teams": strict})
		return
	}
	idx := map[uuid.UUID]int{}
	for i, s := range d.Statuses {
		idx[s.ID] = i
	}
	for _, id := range Unreachable(snap) {
		c.err(CodeStatusUnreachable, "/statuses/"+itoa(idx[id]), map[string]any{"status_id": id.String(), "teams": strict})
	}
}
