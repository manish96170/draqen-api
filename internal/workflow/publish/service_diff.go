package publish

import (
	"sort"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/draft"
)

// Diff compares the live document with the draft document and lists what Apply must write. It is pure: the same two documents always give the
// same Plan. Statuses that exist in the table as soft-deleted rows (a revival, RULE-58) are told apart from new ones by Apply, which reads the rows.
func Diff(wf uuid.UUID, live, next draft.Doc) Plan {
	p := Plan{Workflow: wf, Meta: next.Workflow, Ends: map[uuid.UUID]EdgeEnds{}, Paused: idSet(next.SLAPauseIDs)}
	for _, t := range next.Transitions {
		p.Ends[t.ID] = EdgeEnds{From: t.FromStatusID, To: t.ToStatusID}
	}
	p.MetaChanged = !eqMap(live.Workflow.NameI18n, next.Workflow.NameI18n) || !eqMap(live.Workflow.DescriptionI18n, next.Workflow.DescriptionI18n)
	diffStatuses(&p, live, next)
	diffTransitions(&p, live, next)
	diffGates(&p, live, next)
	diffPauses(&p, live, next)
	return p
}

func diffStatuses(p *Plan, live, next draft.Doc) {
	lm := map[uuid.UUID]draft.Status{}
	for _, s := range live.Statuses {
		lm[s.ID] = s
	}
	nm := map[uuid.UUID]bool{}
	for _, s := range next.Statuses {
		nm[s.ID] = true
		o, ok := lm[s.ID]
		if !ok {
			p.StatusAdded = append(p.StatusAdded, s)
			continue
		}
		fields := statusFields(o, s)
		if len(fields) > 0 || o.SortKey != s.SortKey {
			p.StatusUpdated = append(p.StatusUpdated, StatusChange{Old: o, New: s, Fields: fields, Row: true})
		}
		if o.Category != s.Category {
			p.CategoryChanged = append(p.CategoryChanged, s.ID)
		}
	}
	for _, s := range live.Statuses {
		if !nm[s.ID] {
			p.StatusRemoved = append(p.StatusRemoved, s)
		}
	}
	p.Order = orderOf(next.Statuses)
	p.Reordered = reordered(live.Statuses, next.Statuses) || len(p.StatusAdded) > 0
}

// statusFields names the attributes of a status that differ, in the vocabulary of status.updated.changed.
func statusFields(o, n draft.Status) []string {
	var out []string
	add := func(changed bool, name string) {
		if changed {
			out = append(out, name)
		}
	}
	add(!eqMap(o.NameI18n, n.NameI18n), "name")
	add(!eqMap(o.DescriptionI18n, n.DescriptionI18n), "description")
	add(o.Category != n.Category, "category")
	add(o.Color != n.Color, "color")
	add(!eqMap(o.CustomerLabel, n.CustomerLabel), "customer_label")
	add(o.SystemKey != n.SystemKey, "system_key")
	add(o.IsDefault != n.IsDefault, "is_default")
	return out
}

// orderOf is the picker order: sort key, then id (the order draft.Encode stores).
func orderOf(in []draft.Status) []uuid.UUID {
	sorted := append([]draft.Status{}, in...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].SortKey < sorted[j].SortKey || sorted[i].SortKey == sorted[j].SortKey && sorted[i].ID.String() < sorted[j].ID.String()
	})
	out := make([]uuid.UUID, 0, len(in))
	for _, s := range sorted {
		out = append(out, s.ID)
	}
	return out
}

// reordered is true when the statuses present on both sides changed their relative order.
func reordered(live, next []draft.Status) bool {
	inNext := map[uuid.UUID]bool{}
	for _, s := range next {
		inNext[s.ID] = true
	}
	inLive := map[uuid.UUID]bool{}
	for _, s := range live {
		inLive[s.ID] = true
	}
	var a, b []uuid.UUID
	for _, id := range orderOf(live) {
		if inNext[id] {
			a = append(a, id)
		}
	}
	for _, id := range orderOf(next) {
		if inLive[id] {
			b = append(b, id)
		}
	}
	return !sameIDs(a, b)
}

// diffPauses turns the symmetric difference of the two pause lists into toggles; a status the draft does not hold never gets one.
func diffPauses(p *Plan, live, next draft.Doc) {
	inDraft := map[uuid.UUID]bool{}
	for _, s := range next.Statuses {
		inDraft[s.ID] = true
	}
	was, now := idSet(live.SLAPauseIDs), idSet(next.SLAPauseIDs)
	for _, id := range next.Statuses {
		on, off := now[id.ID], was[id.ID]
		if on != off {
			p.Pauses = append(p.Pauses, PauseChange{StatusID: id.ID, AppliesTo: AppliesToResolution, ReasonKey: ReasonWaitingOnCust, Enabled: on})
			markPause(p, id.ID, next)
		}
	}
}

func markPause(p *Plan, id uuid.UUID, next draft.Doc) {
	for i := range p.StatusUpdated {
		if p.StatusUpdated[i].New.ID == id {
			p.StatusUpdated[i].Fields = append(p.StatusUpdated[i].Fields, "sla_pause")
			return
		}
	}
	for _, s := range next.Statuses {
		if s.ID == id && !isAdded(p, id) {
			p.StatusUpdated = append(p.StatusUpdated, StatusChange{Old: s, New: s, Fields: []string{"sla_pause"}})
		}
	}
}

func isAdded(p *Plan, id uuid.UUID) bool {
	for _, s := range p.StatusAdded {
		if s.ID == id {
			return true
		}
	}
	return false
}

func idSet(in []uuid.UUID) map[uuid.UUID]bool {
	out := make(map[uuid.UUID]bool, len(in))
	for _, id := range in {
		out[id] = true
	}
	return out
}
