package releases_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/releases"
)

var (
	teamA, teamB = uuid.MustParse("00000000-0000-4000-8000-00000000000a"), uuid.MustParse("00000000-0000-4000-8000-00000000000b")
	projX, projY = uuid.MustParse("00000000-0000-4000-8000-0000000000c1"), uuid.MustParse("00000000-0000-4000-8000-0000000000c2")
)

// RULE-23: a workspace version takes any issue, a team version its team's issues, a project version its project's issues.
func TestScopeContainsTable(t *testing.T) {
	ws := releases.Version{ScopeType: releases.ScopeWorkspace}
	team := releases.Version{ScopeType: releases.ScopeTeam, TeamID: &teamA}
	proj := releases.Version{ScopeType: releases.ScopeProject, ProjectID: &projX}
	cases := []struct {
		name string
		v    releases.Version
		team uuid.UUID
		proj *uuid.UUID
		want bool
	}{
		{"workspace takes any issue", ws, teamB, nil, true},
		{"workspace takes a project issue", ws, teamA, &projY, true},
		{"team takes its team", team, teamA, nil, true},
		{"team takes its team even in a project", team, teamA, &projY, true},
		{"team refuses another team", team, teamB, nil, false},
		{"project takes its project", proj, teamB, &projX, true},
		{"project refuses another project", proj, teamA, &projY, false},
		{"project refuses an issue outside any project", proj, teamA, nil, false},
		{"unknown scope refuses", releases.Version{ScopeType: "other"}, teamA, nil, false},
		{"team scope without a team id refuses", releases.Version{ScopeType: releases.ScopeTeam}, teamA, nil, false},
	}
	for _, c := range cases {
		if got := releases.ScopeContains(c.v, c.team, c.proj); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// RULE-22 first half: the scope columns the database CHECK also enforces.
func TestValidateScopeTable(t *testing.T) {
	cases := []struct {
		name       string
		s          releases.ScopeType
		team, proj *uuid.UUID
		path       string // "" = valid
	}{
		{"workspace plain", releases.ScopeWorkspace, nil, nil, ""},
		{"workspace with team", releases.ScopeWorkspace, &teamA, nil, "scope_type"},
		{"workspace with project", releases.ScopeWorkspace, nil, &projX, "scope_type"},
		{"team plain", releases.ScopeTeam, &teamA, nil, ""},
		{"team without team_id", releases.ScopeTeam, nil, nil, "team_id"},
		{"team with project", releases.ScopeTeam, &teamA, &projX, "project_id"},
		{"project plain", releases.ScopeProject, nil, &projX, ""},
		{"project without project_id", releases.ScopeProject, nil, nil, "project_id"},
		{"project with team", releases.ScopeProject, &teamA, &projX, "team_id"},
		{"unknown scope", "galaxy", nil, nil, "scope_type"},
	}
	for _, c := range cases {
		fe := releases.ValidateScope(c.s, c.team, c.proj)
		if (fe == nil) != (c.path == "") || (fe != nil && fe.Path != c.path) {
			t.Errorf("%s: %+v, want path %q", c.name, fe, c.path)
		}
	}
}

func TestCleanNameBounds(t *testing.T) {
	for in, ok := range map[string]bool{"": false, "   ": false, "v1": true, "  v1  ": true} {
		if _, fe := releases.CleanName(in); (fe == nil) != ok {
			t.Errorf("%q: %v", in, fe)
		}
	}
	long := make([]rune, 81)
	for i := range long {
		long[i] = 'x'
	}
	if _, fe := releases.CleanName(string(long)); fe == nil {
		t.Error("81 characters accepted")
	}
	if n, fe := releases.CleanName(string(long[:80])); fe != nil || len([]rune(n)) != 80 {
		t.Errorf("80 characters: %v", fe)
	}
}

func TestProgressPct(t *testing.T) {
	for _, c := range []struct {
		c    releases.Counters
		want float64
	}{{releases.Counters{}, 0}, {releases.Counters{Issues: 3, Done: 1}, 33.33}, {releases.Counters{Issues: 4, Done: 4}, 100}} {
		if got := releases.ProgressPct(c.c); got != c.want {
			t.Errorf("%+v: %v, want %v", c.c, got, c.want)
		}
	}
}
