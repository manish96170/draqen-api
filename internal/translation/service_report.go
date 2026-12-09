package translation

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/translation/glossary"
)

// report aggregates the applied terms by entry and status.
func (j *job) report(all []glossary.AppliedTerm) []AppliedTerm {
	type k struct {
		id     uuid.UUID
		status string
	}
	by := map[k]*AppliedTerm{}
	for _, t := range all {
		key := k{t.EntryID, t.Status}
		if by[key] == nil {
			a := &AppliedTerm{EntryID: t.EntryID, Term: t.Source, Replacement: t.Target, Status: t.Status, Action: "keep"}
			if j.gl.Rules[t.EntryID].Action == glossary.ActionReplace {
				a.Action = "replace"
			}
			m := j.gl.Meta[t.EntryID]
			a.GlossaryID, a.Scope = m.GlossaryID, m.Scope
			by[key] = a
		}
		by[key].Count++
	}
	out := make([]AppliedTerm, 0, len(by))
	for _, a := range by {
		out = append(out, *a)
	}
	sort.Slice(out, func(x, y int) bool {
		if out[x].EntryID != out[y].EntryID {
			return out[x].EntryID.String() < out[y].EntryID.String()
		}
		return out[x].Status < out[y].Status
	})
	return out
}

// docText joins the text nodes of a rebuilt plain-text doc.
func docText(doc []byte) string {
	var n map[string]any
	if json.Unmarshal(doc, &n) != nil {
		return ""
	}
	var sb strings.Builder
	var walk func(any)
	walk = func(v any) {
		m, _ := v.(map[string]any)
		if s, ok := m["text"].(string); ok {
			sb.WriteString(s)
		}
		kids, _ := m["content"].([]any)
		for _, k := range kids {
			walk(k)
		}
	}
	walk(n)
	return sb.String()
}
