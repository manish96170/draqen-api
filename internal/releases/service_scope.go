package releases

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Limits of the contract (PlanningVersionCreate and PlanningVersionPatch).
const (
	maxName        = 80
	maxDescription = 4000
	dateLayout     = "2006-01-02"
)

func bad(path, code, msg string) *FieldError {
	return &FieldError{Path: path, Code: code, Message: msg}
}

// ValidateScope is the first half of RULE-22: a team scope names its team only, a project scope its project only, a workspace scope neither.
// The database CHECK mirrors it.
func ValidateScope(s ScopeType, team, project *uuid.UUID) *FieldError {
	switch s {
	case ScopeWorkspace:
		if team != nil || project != nil {
			return bad("scope_type", "releases.scope_ids_unexpected", "A workspace version names no team and no project.")
		}
	case ScopeTeam:
		if team == nil {
			return bad("team_id", "required", "A team version needs team_id.")
		}
		if project != nil {
			return bad("project_id", "releases.unexpected", "A team version names no project.")
		}
	case ScopeProject:
		if project == nil {
			return bad("project_id", "required", "A project version needs project_id.")
		}
		if team != nil {
			return bad("team_id", "releases.unexpected", "A project version names no team.")
		}
	default:
		return bad("scope_type", "invalid", "scope_type must be workspace, team or project.")
	}
	return nil
}

// ScopeContains is RULE-23: a workspace version takes any issue, a team version the issues of its team, a project version the issues of its
// project. issueProject is nil for an issue outside any project.
func ScopeContains(v Version, issueTeam uuid.UUID, issueProject *uuid.UUID) bool {
	switch v.ScopeType {
	case ScopeWorkspace:
		return true
	case ScopeTeam:
		return v.TeamID != nil && *v.TeamID == issueTeam
	case ScopeProject:
		return v.ProjectID != nil && issueProject != nil && *v.ProjectID == *issueProject
	}
	return false
}

// CleanName trims name and checks the contract bounds.
func CleanName(name string) (string, *FieldError) {
	n := strings.TrimSpace(name)
	if c := utf8.RuneCountInString(n); c < 1 || c > maxName {
		return "", bad("name", "too_long", "name must be 1 to 80 characters.")
	}
	return n, nil
}

func checkDescription(d *string) *FieldError {
	if d != nil && utf8.RuneCountInString(*d) > maxDescription {
		return bad("description", "too_long", "description is at most 4000 characters.")
	}
	return nil
}

func parseDate(path string, s string) (*time.Time, *FieldError) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return nil, bad(path, "invalid_date", "Use a date as YYYY-MM-DD.")
	}
	return &t, nil
}

func optDate(path string, o Opt[string]) (Opt[time.Time], *FieldError) {
	if !o.Set || o.Val == nil {
		return Opt[time.Time]{Set: o.Set}, nil
	}
	t, fe := parseDate(path, *o.Val)
	return Opt[time.Time]{Set: true, Val: t}, fe
}
