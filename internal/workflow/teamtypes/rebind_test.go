package teamtypes_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/workflow/rebind"
	"github.com/manish96170/draqen-api/internal/workflow/teamtypes"
)

func inWF2(m ...rebind.Pair) teamtypes.Input {
	return teamtypes.Input{ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, wf2, true, 1, m...)}}
}

// RULE-29: the 409 body of workflow.unmapped_issues lists every status that holds issues and has no mapping.
func TestRebindWithoutMappingIs409UnmappedIssues(t *testing.T) {
	s := newStore()
	s.used[typA] = []rebind.Used{{StatusID: s1a, Count: 7}, {StatusID: s1b, Count: 2}}
	_, err := put(t, s, &fakeAuthz{}, inWF2(rebind.Pair{From: s1a, To: s2a, Basis: rebind.BasisManual}))
	c, ae := code(err)
	if c != teamtypes.ProblemUnmapped || ae.Status != 409 {
		t.Fatalf("err %v", err)
	}
	rows, ok := ae.Extensions["required_mapping"].([]map[string]any)
	if !ok || len(rows) != 1 || rows[0]["from_status_id"] != s1b || rows[0]["issue_count"] != 2 || rows[0]["issue_type_id"] != typA {
		t.Fatalf("required_mapping = %#v", ae.Extensions["required_mapping"])
	}
	if ae.Extensions["code"] != teamtypes.CodeUnmappedIssues || s.rows[typA].WorkflowID != wf1 || len(s.jobs) != 0 {
		t.Fatalf("binding or jobs moved: %+v %v", s.rows[typA], s.jobs)
	}
}

func TestRebindWithCompleteMappingQueuesTheJobAndKeepsTheOldBinding(t *testing.T) {
	s := newStore()
	s.used[typA] = []rebind.Used{{StatusID: s1a, Count: 7}}
	res, err := put(t, s, &fakeAuthz{}, inWF2(rebind.Pair{From: s1a, To: s2a, Basis: rebind.BasisManual}))
	if err != nil {
		t.Fatal(err)
	}
	if res.JobID == uuid.Nil || len(s.jobs) != 1 {
		t.Fatalf("job %v, queued %d", res.JobID, len(s.jobs))
	}
	j := s.jobs[0]
	if j.TeamID != team || j.IssueTypeID != typA || j.FromWorkflowID != wf1 || j.ToWorkflowID != wf2 || len(j.Mapping) != 1 {
		t.Fatalf("payload %+v", j)
	}
	if s.rows[typA].WorkflowID != wf1 {
		t.Fatalf("the binding must switch with the job's last batch, not now: %s", s.rows[typA].WorkflowID)
	}
}

func TestRebindWithoutIssuesSwitchesAtOnce(t *testing.T) {
	s := newStore()
	res, err := put(t, s, &fakeAuthz{}, inWF2())
	if err != nil || res.JobID != uuid.Nil || len(s.jobs) != 0 || s.rows[typA].WorkflowID != wf2 {
		t.Fatalf("err %v job %v rows %+v", err, res.JobID, s.rows[typA])
	}
}

func TestRebindMappingToAForeignStatusDoesNotCover(t *testing.T) {
	s := newStore()
	s.used[typA] = []rebind.Used{{StatusID: s1a, Count: 1}}
	_, err := put(t, s, &fakeAuthz{}, inWF2(rebind.Pair{From: s1a, To: s1b}))
	if c, ae := code(err); c != teamtypes.ProblemUnmapped || ae.Extensions["code"] != teamtypes.CodeUnmappedIssues {
		t.Fatalf("a target outside the new workflow must not count as a mapping: %v", err)
	}
}

func TestEditWhileRebindRunsIs409AndWritesNothing(t *testing.T) {
	s := newStore()
	s.running[typA] = true
	_, err := put(t, s, &fakeAuthz{}, teamtypes.Input{ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, wf1, true, 9)}})
	c, ae := code(err)
	if c != apperr.Code(teamtypes.CodeRebindRunning) || ae.Extensions["code"] != teamtypes.CodeRebindRunning || s.rows[typA].Position != 1 {
		t.Fatalf("err %v rows %+v", err, s.rows[typA])
	}
}

func TestSecondRebindInOneRequestIsRefused(t *testing.T) {
	s := newStore()
	s.rows[typB] = teamtypes.Row{IssueTypeID: typB, WorkflowID: wf1, Enabled: true}
	s.used[typA] = []rebind.Used{{StatusID: s1a, Count: 1}}
	s.used[typB] = []rebind.Used{{StatusID: s1a, Count: 1}}
	m := rebind.Pair{From: s1a, To: s2a}
	in := teamtypes.Input{ExpectedVersion: 3, Items: []teamtypes.ItemInput{item(typA, wf2, true, 1, m), item(typB, wf2, true, 2, m)}}
	_, err := put(t, s, &fakeAuthz{}, in)
	if c, ae := code(err); c != apperr.CodeValidationFailed || ae.Fields[0].Code != teamtypes.CodeOneRebind || len(s.jobs) != 0 || s.rows[typB].WorkflowID != wf1 {
		t.Fatalf("err %v jobs %d", err, len(s.jobs))
	}
}
