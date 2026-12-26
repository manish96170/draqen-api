package workflowhttp_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/gen"
)

func wfPath(suffix string) string { return "/v1/workflows/" + wf1.String() + suffix }

func TestMountedLifecycleRoutes(t *testing.T) {
	want := map[string][]string{"getWorkflow": {"workflow.read"}, "proposeStatusMapping": {"workflow.read"}, "listGateTypes": {"gate.read"},
		"archiveWorkflow": {"workflow.edit"}, "restoreWorkflow": {"workflow.edit"}, "validateWorkflowDraft": {"workflow.edit"}, "discardWorkflowDraft": {"workflow.edit"},
		"patchWorkflowDraft":     {"gate.manage", "sla.policy.manage", "workflow.edit", "workflow.transitions.edit"},
		"publishWorkflowDraft":   {"workflow.publish"},
		"restoreWorkflowVersion": {"config.version.restore", "workflow.publish"}}
	got := map[string]bool{}
	for _, r := range gen.Routes {
		if a, ok := want[r.OperationID]; ok {
			got[r.OperationID] = true
			if strings.Join(r.Permissions, ",") != strings.Join(a, ",") {
				t.Errorf("%s atoms %v, want %v", r.OperationID, r.Permissions, a)
			}
		}
		switch r.OperationID {
		case "listWorkflows", "createWorkflow", "listWorkflowVersions":
			t.Errorf("%s is mounted: it must stay designed (see LifecycleModule)", r.OperationID)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("mounted %v", got)
	}
}

func TestGetWorkflowAndMissing(t *testing.T) {
	l := newLife()
	s := lifeServer(t, l, &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	r := s.Do(t, me, "GET", wfPath(""), nil)
	if r.Status != 200 || !strings.Contains(string(r.Body), `"published_version":1`) || !strings.Contains(string(r.Body), `"archived_at":null`) {
		t.Fatalf("get %d %s", r.Status, r.Body)
	}
	if r = s.Do(t, me, "GET", "/v1/workflows/"+wf2.String(), nil); r.Status != 404 {
		t.Fatalf("missing %d", r.Status)
	}
	if r = s.Do(t, me, "GET", wfPath("?include=other"), nil); r.Status != 400 {
		t.Fatalf("include %d", r.Status)
	}
	if r = s.Do(t, me, "GET", "/v1/workflows/nope", nil); r.Status != 400 {
		t.Fatalf("bad id %d", r.Status)
	}
	g := lifeServer(t, newLife(), denying("workflow.read"))
	if r = g.Do(t, g.Member(t, g.Workspace("alpha", "active"), "internal"), "GET", wfPath(""), nil); r.Status != 404 {
		t.Fatalf("read denied hides the workflow: %d", r.Status)
	}
}

func TestArchiveRestoreAndGuard(t *testing.T) {
	l := newLife()
	s := lifeServer(t, l, &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	if r := s.Do(t, me, "POST", wfPath("/archive"), nil); r.Status != 200 {
		t.Fatalf("archive %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, me, "POST", wfPath("/restore"), nil); r.Status != 200 {
		t.Fatalf("restore %d %s", r.Status, r.Body)
	}
	l.bound = true
	if r := s.Do(t, me, "POST", wfPath("/archive"), nil); r.Status != http.StatusConflict {
		t.Fatalf("bound workflow: %d", r.Status)
	}
	g := lifeServer(t, newLife(), denying("workflow.edit"))
	gm := g.Member(t, g.Workspace("alpha", "active"), "internal")
	for _, p := range []string{"/archive", "/restore"} {
		if r := g.Do(t, gm, "POST", wfPath(p), nil); r.Status != 403 {
			t.Errorf("%s denied: %d", p, r.Status)
		}
	}
}

func TestStatusMappingAndGateTypes(t *testing.T) {
	s := lifeServer(t, newLife(), &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	r := s.Do(t, me, "GET", wfPath("/status-mapping?to="+wf2.String()), nil)
	if r.Status != 200 || !strings.Contains(string(r.Body), `"basis":"same_name"`) {
		t.Fatalf("mapping %d %s", r.Status, r.Body)
	}
	if r = s.Do(t, me, "GET", wfPath("/status-mapping?to="+wf1.String()), nil); r.Status != 404 {
		t.Fatalf("unknown target %d", r.Status)
	}
	if r = s.Do(t, me, "GET", wfPath("/status-mapping"), nil); r.Status != 400 {
		t.Fatalf("no target %d", r.Status)
	}
	if r = s.Do(t, me, "GET", "/v1/gate-types", nil); r.Status != 200 || !strings.Contains(string(r.Body), `"comment_required"`) {
		t.Fatalf("gate types %d %s", r.Status, r.Body)
	}
	g := lifeServer(t, newLife(), denying("gate.read"))
	if r = g.Do(t, g.Member(t, g.Workspace("alpha", "active"), "internal"), "GET", "/v1/gate-types", nil); r.Status != 403 {
		t.Fatalf("gate.read denied %d", r.Status)
	}
}
