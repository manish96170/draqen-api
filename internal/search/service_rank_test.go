package search

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRankIssuesIsDeterministic(t *testing.T) {
	tm := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	a, b := uuid.MustParse("00000000-0000-0000-0000-000000000001"), uuid.MustParse("00000000-0000-0000-0000-000000000002")
	got := RankIssues([]RankedIssue{{ID: a, Tier: 1, Score: 10, UpdatedAt: tm}, {ID: b, Tier: 1, Score: 10, UpdatedAt: tm}, {ID: a, Tier: 0, Score: 1, UpdatedAt: tm}})
	if got[0].Tier != 0 || got[1].ID != b || got[2].ID != a {
		t.Fatalf("unexpected order: %#v", got)
	}
}

func TestRankIssuesCapsResults(t *testing.T) {
	in := make([]RankedIssue, MaxResults+1)
	if got := RankIssues(in); len(got) != MaxResults {
		t.Fatalf("length = %d", len(got))
	}
}
