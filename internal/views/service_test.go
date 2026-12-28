package views

import (
	"testing"

	"github.com/google/uuid"
	"github.com/manish96170/draqen-api/internal/filter"
)

func TestLimitsRespectScope(t *testing.T) {
	if err := limitOK(MaxPersonal-1, ScopePersonal); err != nil {
		t.Fatal(err)
	}
	if err := limitOK(MaxPersonal, ScopePersonal); err == nil {
		t.Fatal("personal limit accepted")
	}
	if err := limitOK(MaxShared-1, ScopeTeam); err != nil {
		t.Fatal(err)
	}
	if err := limitOK(MaxShared, ScopeWorkspace); err == nil {
		t.Fatal("shared limit accepted")
	}
}

func TestCreateInputRequiresValidScopeAndTeam(t *testing.T) {
	in := CreateInput{Entity: filter.EntityIssue, Scope: ScopeTeam, Name: "Queue"}
	if err := validateCreate(in); err == nil {
		t.Fatal("team view without a team accepted")
	}
	in.TeamID = uuid.New()
	if err := validateCreate(in); err != nil {
		t.Fatal(err)
	}
}

func TestSeedFilterKeepsTeamAndActiveStates(t *testing.T) {
	team := uuid.New()
	f := seedFilter(team, "team.active")
	got := f["team"].(map[string]any)["eq"]
	if got != team.String() {
		t.Fatalf("team = %v", got)
	}
	state, ok := f["state"].(map[string]any)
	if !ok || state["type"] == nil {
		t.Fatal("active filter omits state")
	}
}

func TestPageCap(t *testing.T) {
	if err := pageOK(PageRequest{First: MaxPage}); err != nil {
		t.Fatal(err)
	}
	if err := pageOK(PageRequest{First: MaxPage + 1}); err == nil {
		t.Fatal("over-cap page accepted")
	}
}
