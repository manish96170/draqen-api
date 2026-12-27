package search

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// RankedIssue is deliberately small: U13 owns display fields and snippets.
type RankedIssue struct {
	ID        uuid.UUID
	Tier      int
	Score     int
	UpdatedAt time.Time
}

// RankIssues imposes the complete public relevance order, including its UUID
// tie-breaker, making pagination reproducible across equal FTS ranks.
func RankIssues(in []RankedIssue) []RankedIssue {
	out := slices.Clone(in)
	slices.SortFunc(out, func(a, b RankedIssue) int {
		if a.Tier != b.Tier {
			return a.Tier - b.Tier
		}
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return stringsCompareDesc(a.ID.String(), b.ID.String())
	})
	if len(out) > MaxResults {
		out = out[:MaxResults]
	}
	return out
}

func stringsCompareDesc(a, b string) int {
	if a > b {
		return -1
	}
	if a < b {
		return 1
	}
	return 0
}
