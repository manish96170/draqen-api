package fieldcfg

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// untriaged are the status categories in which customer_editable=until_triaged still allows an edit (RULE-54, D-F06-5).
var untriaged = []string{"triage", "backlog", "unstarted"}

// ForActor is the per-user step of F06 8.6: it drops hidden fields, fields the actor may not view (CanView; a nil func denies), archived fields
// unless IncludeArchived, and for customers every field without customer_visible. Order is that of Effective (group rank, sort_key). A nil issue is a create.
func (s *Service) ForActor(_ context.Context, e *Effective, a ActorView, issue *IssueView) ([]ResolvedField, error) {
	out := make([]ResolvedField, 0, len(e.Items))
	for i := range e.Items {
		r := e.Items[i]
		if !r.IsVisible || (r.Archived && !a.IncludeArchived) || a.CanView == nil || !a.CanView(r.Key) {
			continue
		}
		if a.Customer && !r.CustomerVisible {
			continue
		}
		out = append(out, resolveFor(r, a, issue))
	}
	return out, nil
}

func resolveFor(r Resolved, a ActorView, issue *IssueView) ResolvedField {
	f := ResolvedField{Resolved: r, Visible: true}
	f.Label, f.Help = pickLang(r.LabelI18n, a.Langs), pickLang(r.HelpI18n, a.Langs)
	f.Editable = !r.Archived && a.CanEdit != nil && a.CanEdit(r.Key) && editRight(r, a) && customerRight(r, a, issue)
	if !r.Archived {
		f.RequiredOnCreate = r.RequiredMode == RequiredOnCreate || r.RequiredMode == RequiredAlways
		f.RequiredAlways = r.RequiredMode == RequiredAlways
	}
	f.RequiredOnTransition = TransitionTargets{StatusIDs: []uuid.UUID{}, Categories: []string{}}
	if r.RequiredMode == RequiredOnTransition && !r.Archived {
		f.RequiredOnTransition = TransitionTargets{StatusIDs: nonNilSlice(r.RequiredStatusIDs), Categories: nonNilSlice(r.RequiredStatusCategories)}
	}
	return f
}

func pickLang(m map[string]string, chain []string) string {
	for _, l := range append(slices.Clone(chain), "en") {
		if v, ok := m[l]; ok {
			return v
		}
	}
	return ""
}

func editRight(r Resolved, a ActorView) bool {
	if r.EditMode != EditRestricted {
		return true
	}
	if r.EditableBy == nil {
		return false
	}
	return anyIn(r.EditableBy.RoleIDs, a.RoleIDs) || anyIn(r.EditableBy.GroupIDs, a.GroupIDs)
}

func anyIn(allowed, have []uuid.UUID) bool {
	for _, h := range have {
		if slices.Contains(allowed, h) {
			return true
		}
	}
	return false
}

// customerRight: staff are not limited; a customer edits per customer_editable, until_triaged by the issue status category (a create counts as untriaged).
func customerRight(r Resolved, a ActorView, issue *IssueView) bool {
	if !a.Customer {
		return true
	}
	switch r.CustomerEditable {
	case CustomerAlways:
		return r.CustomerVisible
	case CustomerUntilTriaged:
		return r.CustomerVisible && (issue == nil || slices.Contains(untriaged, issue.StatusCategory))
	}
	return false
}
