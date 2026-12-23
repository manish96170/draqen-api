package workflowhttp_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

func TestPatchBelowPlusPublishesInOneRequest(t *testing.T) {
	l := newLife()
	s := lifeServer(t, l, &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	body := map[string]any{"ops": []any{map[string]any{"op": "workflow.update_meta", "args": map[string]any{"name_i18n": map[string]string{"en": "Two"}}}}}
	r := s.Do(t, me, "PATCH", wfPath(""), body)
	if r.Status != 200 || !strings.Contains(string(r.Body), `"published":true`) || !strings.Contains(string(r.Body), `"draft":null`) || !strings.Contains(string(r.Body), `"version":7`) {
		t.Fatalf("below Plus %d %s", r.Status, r.Body)
	}
	if strings.Join(l.calls, ",") != "direct" || len(l.directIn.Ops) != 1 {
		t.Fatalf("calls %v: the draft service must not run below Plus (RULE-57)", l.calls)
	}
}

func TestPatchOnPlusKeepsADraftAndValidates(t *testing.T) {
	l := newLife()
	l.plus = true
	s := lifeServer(t, l, &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	body := map[string]any{"expected_draft_version": 3, "ops": []any{map[string]any{"op": "status.reorder", "args": map[string]any{}}}}
	r := s.Do(t, me, "PATCH", wfPath(""), body)
	if r.Status != 200 || !strings.Contains(string(r.Body), `"published":false`) || !strings.Contains(string(r.Body), `"base_version":2`) || strings.Join(l.calls, ",") != "patch,validate-draft" {
		t.Fatalf("Plus %d %s calls %v", r.Status, r.Body, l.calls)
	}
	if l.patchIn.ExpectedVersion != 3 || l.patchIn.WorkflowID != wf1 {
		t.Fatalf("input %+v", l.patchIn)
	}
	l.calls = nil
	no := false
	body["validate"] = no
	if r = s.Do(t, me, "PATCH", wfPath(""), body); r.Status != 200 || strings.Join(l.calls, ",") != "patch" {
		t.Fatalf("validate false: %d %v", r.Status, l.calls)
	}
}

func TestPatchBodyProblemsAndDenial(t *testing.T) {
	s := lifeServer(t, newLife(), &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	for name, c := range map[string]struct {
		body string
		want int
	}{"no ops": {`{"ops":[]}`, 422}, "op without name": {`{"ops":[{"args":{}}]}`, 422}, "unknown op key": {`{"ops":[{"op":"x","args":{},"z":1}]}`, 400}, "unknown field": {`{"ops":[{"op":"x"}],"z":1}`, 400}, "empty": {``, 400}} {
		if r := s.Do(t, me, "PATCH", wfPath(""), c.body); r.Status != c.want {
			t.Errorf("%s: %d want %d %s", name, r.Status, c.want, r.Body)
		}
	}
	g := lifeServer(t, newLife(), denying("workflow.edit"))
	gm := g.Member(t, g.Workspace("alpha", "active"), "internal")
	if r := g.Do(t, gm, "PATCH", wfPath(""), `{"ops":[{"op":"workflow.update_meta","args":{}}]}`); r.Status != 403 {
		t.Fatalf("denied %d", r.Status)
	}
}

func TestValidateDiscardPublishRestoreVersion(t *testing.T) {
	l := newLife()
	l.pubOut = publish.PublishResult{Number: 5, VersionID: id("v5")}
	s := lifeServer(t, l, &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	if r := s.Do(t, me, "POST", wfPath("/validate"), nil); r.Status != 200 || !strings.Contains(string(r.Body), `"workflow.no_default_status"`) || !strings.Contains(string(r.Body), `"ok":false`) {
		t.Fatalf("validate %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, me, "DELETE", wfPath("/draft"), nil); r.Status != 204 {
		t.Fatalf("discard %d", r.Status)
	}
	l.nodraft = true
	if r := s.Do(t, me, "DELETE", wfPath("/draft"), nil); r.Status != 404 {
		t.Fatalf("no draft %d", r.Status)
	}
	if r := s.Do(t, me, "POST", wfPath("/publish"), map[string]any{"expected_draft_version": 4, "comment": "go"}); r.Status != 200 || !strings.Contains(string(r.Body), `"version":5`) || l.pubIn.Comment != "go" || l.pubIn.ExpectedDraftVersion != 4 {
		t.Fatalf("publish %d %s %+v", r.Status, r.Body, l.pubIn)
	}
	if r := s.Do(t, me, "POST", wfPath("/publish"), map[string]any{"comment": "x"}); r.Status != 400 {
		t.Fatalf("no expected version %d", r.Status)
	}
	if r := s.Do(t, me, "POST", wfPath("/versions/3/restore"), nil); r.Status != 200 || !strings.Contains(string(r.Body), `"published":false`) || l.restoreIn.Number != 3 {
		t.Fatalf("restore version %d %s", r.Status, r.Body)
	}
	if r := s.Do(t, me, "POST", wfPath("/versions/0/restore"), nil); r.Status != 404 {
		t.Fatalf("version 0 %d", r.Status)
	}
}

func TestPublishOutcomesAreProblems(t *testing.T) {
	l := newLife()
	s := lifeServer(t, l, &gate{})
	me := s.Member(t, s.Workspace("alpha", "active"), "internal")
	body := map[string]any{"expected_draft_version": 1}
	l.pubOut = publish.PublishResult{Outcome: config.OutcomeConflicted, DraftID: id("draft")}
	if r := s.Do(t, me, "POST", wfPath("/publish"), body); r.Status != http.StatusConflict {
		t.Fatalf("conflicted %d %s", r.Status, r.Body)
	}
	l.pubOut = publish.PublishResult{Outcome: config.OutcomeInvalid, Validation: config.Validation{Errors: []config.Issue{{Path: "/statuses", Code: "workflow.no_default_status", Message: "m"}}}}
	if r := s.Do(t, me, "POST", wfPath("/publish"), body); r.Status != 422 || !strings.Contains(string(r.Body), "workflow.no_default_status") {
		t.Fatalf("invalid %d %s", r.Status, r.Body)
	}
}

func TestPublishAndRestoreVersionNeedBothAtoms(t *testing.T) {
	for _, atom := range []string{"config.version.restore", "workflow.publish"} {
		l := newLife()
		g := lifeServer(t, l, denying(atom))
		gm := g.Member(t, g.Workspace("alpha", "active"), "internal")
		if r := g.Do(t, gm, "POST", wfPath("/versions/1/restore"), nil); r.Status != 403 || len(l.calls) != 0 {
			t.Errorf("%s denied: %d %v", atom, r.Status, l.calls)
		}
	}
	g := lifeServer(t, newLife(), denying("workflow.publish"))
	if r := g.Do(t, g.Member(t, g.Workspace("alpha", "active"), "internal"), "POST", wfPath("/publish"), map[string]any{"expected_draft_version": 1}); r.Status != 403 {
		t.Fatalf("publish denied %d", r.Status)
	}
}

func TestPatchOpShapeIs400OnBothPaths(t *testing.T) {
	for name, plus := range map[string]bool{"direct": false, "draft": true} {
		l := newLife()
		l.plus = plus
		s := lifeServer(t, l, &gate{})
		me := s.Member(t, s.Workspace("alpha", "active"), "internal")
		if r := s.Do(t, me, "PATCH", wfPath(""), `{"ops":[{"op":"x","args":{},"z":1}]}`); r.Status != 400 {
			t.Errorf("%s unknown op key: %d %s", name, r.Status, r.Body)
		}
		if r := s.Do(t, me, "PATCH", wfPath(""), `{"ops":[{"args":{}}]}`); r.Status != 422 {
			t.Errorf("%s op without name: %d %s", name, r.Status, r.Body)
		}
		if r := s.Do(t, me, "PATCH", wfPath(""), `{"ops":[]}`); r.Status != 422 {
			t.Errorf("%s empty ops: %d %s", name, r.Status, r.Body)
		}
	}
}
