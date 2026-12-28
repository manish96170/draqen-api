package search

import (
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/filter"
)

func TestIssuePlanUsesBoundPrefixTSQueryAndHardCap(t *testing.T) {
	plan, err := buildIssuePlan(filter.Compiled{Where: "i.workspace_id = $1::uuid AND /*vis*/ (i.team_id = $2::uuid) AND (TRUE)", Args: []any{"ws", "team"}}, TSQuery{Text: "'abc':*"}, true, 20, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"to_tsquery('simple', $3::text)", "/*vis*/", "LIMIT 500", "LIMIT $4"} {
		if !strings.Contains(plan.SQL, want) {
			t.Fatalf("SQL missing %q:\n%s", want, plan.SQL)
		}
	}
	if strings.Contains(strings.ToLower(plan.SQL), "trgm") || strings.Contains(plan.SQL, "LIKE") {
		t.Fatalf("title search is not FTS-only:\n%s", plan.SQL)
	}
	if got := plan.Args[2]; got != "'abc':*" {
		t.Fatalf("tsquery arg = %#v", got)
	}
	if plan.Args[3] != 20 || strings.Contains(plan.SQL, "501") {
		t.Fatalf("plan can exceed cap: %#v\n%s", plan.Args, plan.SQL)
	}
}

func TestIssuePlanRejectsOverCapPage(t *testing.T) {
	if _, err := buildIssuePlan(filter.Compiled{}, TSQuery{Text: "'x'"}, false, MaxResults+1, nil); err != ErrBadPageSize {
		t.Fatalf("error = %v", err)
	}
}

func TestIssuePlanAtMaxReturnsAtMostMaxResults(t *testing.T) {
	plan, err := buildIssuePlan(filter.Compiled{Where: "FALSE"}, TSQuery{Text: "'x'"}, false, MaxResults, nil)
	if err != nil || plan.Limit != MaxResults || plan.Args[len(plan.Args)-1] != MaxResults || strings.Contains(plan.SQL, "501") {
		t.Fatalf("cap plan = %#v, %v", plan, err)
	}
}
