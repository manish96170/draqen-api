package workflowhttp_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/workflow/rebind"
)

func TestUnmappedAnd202(t *testing.T) {
	m := newMem()
	m.used = []rebind.Used{{StatusID: s1, Count: 3}}
	s := newServer(t, &gate{}, m)
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	path := "/v1/teams/" + team.String() + "/issue-types"
	item := map[string]any{"issue_type_id": typA, "workflow_id": wf2, "enabled": true, "position": 0}
	r := s.Do(t, me, "PUT", path, map[string]any{"expected_version": 1, "items": []any{item}})
	var p struct {
		Code       string
		Fields     []struct{ Code string }
		Status     int
		Extensions struct {
			Code            string `json:"code"`
			RequiredMapping []struct {
				IssueTypeID  uuid.UUID `json:"issue_type_id"`
				FromStatusID uuid.UUID `json:"from_status_id"`
				IssueCount   int       `json:"issue_count"`
			} `json:"required_mapping"`
		}
	}
	r.JSON(t, &p)
	if r.Status != 409 || p.Code != "workflow_unmapped_issues" || len(p.Fields) != 1 || p.Fields[0].Code != "workflow.unmapped_issues" || p.Extensions.Code != "workflow.unmapped_issues" || len(p.Extensions.RequiredMapping) != 1 ||
		p.Extensions.RequiredMapping[0].FromStatusID != s1 || p.Extensions.RequiredMapping[0].IssueCount != 3 || p.Extensions.RequiredMapping[0].IssueTypeID != typA {
		t.Fatalf("409 body: %d %s", r.Status, r.Body)
	}
	item["status_mapping"] = []any{map[string]any{"from_status_id": s1, "to_status_id": s2, "basis": "manual"}}
	r = s.Do(t, me, "PUT", path, map[string]any{"expected_version": 1, "items": []any{item}})
	var job struct {
		JobID uuid.UUID `json:"job_id"`
	}
	r.JSON(t, &job)
	if r.Status != http.StatusAccepted || job.JobID == uuid.Nil || m.jobs != 1 {
		t.Fatalf("202: %d %s", r.Status, r.Body)
	}
}

func TestPutNeedsBothAtomsAndGetNeedsRead(t *testing.T) {
	for _, atom := range []string{"issue_type.enable", "team.settings.workflow.edit"} {
		g := denying(atom)
		m := newMem()
		s := newServer(t, g, m)
		me := s.Member(t, s.Workspace("alpha", "active"), "internal")
		r := s.Do(t, me, "PUT", "/v1/teams/"+team.String()+"/issue-types", map[string]any{"expected_version": 1, "items": []any{}})
		if r.Status != 403 && r.Status != 404 || m.version != 1 {
			t.Errorf("%s denied: %d, version %d", atom, r.Status, m.version)
		}
	}
	g := denying("workflow.read")
	s := newServer(t, g, newMem())
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	if r := s.Do(t, me, "GET", "/v1/teams/"+team.String()+"/issue-types", nil); r.Status != 404 && r.Status != 403 {
		t.Errorf("read denied: %d", r.Status)
	}
}
