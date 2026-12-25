package workflowhttp_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/workflow/publish"
)

const publishBody = `{"expected_draft_version":1,"comment":"c"}`

var patchBody = map[string]any{"ops": []any{map[string]any{"op": "workflow.update_meta", "args": map[string]any{"name_i18n": map[string]string{"en": "Two"}}}}}

var replayCases = []struct {
	name, call, method, path string
	body                     any
}{
	{"archiveWorkflow", "archive", "POST", "/archive", nil},
	{"restoreWorkflow", "restore", "POST", "/restore", nil},
	{"patchWorkflowDraft", "direct", "PATCH", "", patchBody},
	{"publishWorkflowDraft", "publish", "POST", "/publish", publishBody},
	{"restoreWorkflowVersion", "restore-version", "POST", "/versions/1/restore", nil},
}

func TestRetryAfterALostResponseReplaysTheOriginalAnswer(t *testing.T) {
	for _, c := range replayCases {
		r := newReplayRig(t)
		r.l.pubOut = publish.PublishResult{Outcome: config.OutcomePublished, Number: 3}
		first := r.do(t, r.alice, c.method, wfPath(c.path), "k1", c.body)
		second := r.do(t, r.alice, c.method, wfPath(c.path), "k1", c.body)
		if first.Status != 200 || second.Status != 200 || string(second.Body) != string(first.Body) || second.Header.Get("Idempotent-Replay") != "true" {
			t.Fatalf("%s: first %d %s, replay %d %s %v", c.name, first.Status, first.Body, second.Status, second.Body, second.Header)
		}
		if n := r.runs(c.call); n != 1 {
			t.Fatalf("%s: executed %d times: a replay must not write again (no second version, epoch or event)", c.name, n)
		}
	}
}

func TestSameKeyDifferentBodyIsRefused(t *testing.T) {
	r := newReplayRig(t)
	r.l.pubOut = publish.PublishResult{Outcome: config.OutcomePublished, Number: 3}
	r.do(t, r.alice, "POST", wfPath("/publish"), "k1", publishBody)
	req, _ := http.NewRequest(http.MethodPost, r.s.URL+wfPath("/publish"), strings.NewReader(`{"expected_draft_version":2}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "k1")
	req.Header.Set("Authorization", r.alice.Token)
	req.Header.Set("X-Draqen-Workspace", "alpha")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict && resp.StatusCode != http.StatusUnprocessableEntity || r.runs("publish") != 1 {
		t.Fatalf("status %d runs %d", resp.StatusCode, r.runs("publish"))
	}
}

func TestOtherActorNeverReplays(t *testing.T) {
	for _, c := range replayCases {
		r := newReplayRig(t)
		r.l.pubOut = publish.PublishResult{Outcome: config.OutcomePublished, Number: 3}
		r.do(t, r.alice, c.method, wfPath(c.path), "k1", c.body)
		got := r.do(t, r.bob, c.method, wfPath(c.path), "k1", c.body)
		if got.Header.Get("Idempotent-Replay") != "" || r.runs(c.call) != 2 {
			t.Fatalf("%s: bob replayed alice: %d runs %d", c.name, got.Status, r.runs(c.call))
		}
	}
}

func TestReplayAfterRevocationIsRefused(t *testing.T) {
	for _, c := range replayCases {
		r := newReplayRig(t)
		r.l.pubOut = publish.PublishResult{Outcome: config.OutcomePublished, Number: 3}
		r.do(t, r.alice, c.method, wfPath(c.path), "k1", c.body)
		r.g.deny[r.alice.Actor.UserID.String()] = true
		r.g.take()
		got := r.do(t, r.alice, c.method, wfPath(c.path), "k1", c.body)
		if got.Status != http.StatusForbidden && got.Status != http.StatusNotFound || strings.Contains(string(got.Body), `"version"`) {
			t.Fatalf("%s: revoked caller got %d %s", c.name, got.Status, got.Body)
		}
		if r.runs(c.call) != 1 {
			t.Fatalf("%s: executed %d times", c.name, r.runs(c.call))
		}
	}
}

// Each replay asks exactly the atoms the handler and the service ask before the same write, derived from the request.
func TestReplayAuthorizeAsksTheHandlerAtoms(t *testing.T) {
	op := func(name string) map[string]any {
		return map[string]any{"ops": []any{map[string]any{"op": name, "args": map[string]any{}}}}
	}
	cases := []struct {
		name, method, path string
		body               any
		atoms              []string
	}{
		{"archive", "POST", "/archive", nil, []string{"workflow.edit"}},
		{"restore", "POST", "/restore", nil, []string{"workflow.edit"}},
		{"publish", "POST", "/publish", publishBody, []string{"workflow.publish"}},
		{"version restore", "POST", "/versions/1/restore", nil, []string{"config.version.restore", "workflow.publish"}},
		{"patch meta", "PATCH", "", op("workflow.update_meta"), []string{"workflow.edit"}},
		{"patch transition", "PATCH", "", op("transition.add"), []string{"workflow.edit", "workflow.transitions.edit"}},
		{"patch acl", "PATCH", "", op("acl.add"), []string{"workflow.edit", "workflow.transitions.edit"}},
		{"patch gate", "PATCH", "", op("gate.add"), []string{"workflow.edit", "gate.manage"}},
		{"patch sla", "PATCH", "", op("status.set_sla_pause"), []string{"workflow.edit", "sla.policy.manage"}},
	}
	for _, c := range cases {
		r := newReplayRig(t)
		r.l.pubOut = publish.PublishResult{Outcome: config.OutcomePublished, Number: 3}
		if first := r.do(t, r.alice, c.method, wfPath(c.path), "k", c.body); first.Status != 200 {
			t.Fatalf("%s: first %d %s", c.name, first.Status, first.Body)
		}
		r.g.take()
		if again := r.do(t, r.alice, c.method, wfPath(c.path), "k", c.body); again.Status != 200 {
			t.Fatalf("%s: replay %d", c.name, again.Status)
		}
		if got := r.g.take(); strings.Join(got, ",") != strings.Join(c.atoms, ",") {
			t.Fatalf("%s: replay asked %v, want %v", c.name, got, c.atoms)
		}
	}
}

// A refused publish (conflict) changes nothing: the same key repeats the refusal without running the publish again, and a new key runs it.
func TestRefusedPublishLeavesNothingToReplay(t *testing.T) {
	r := newReplayRig(t)
	r.l.pubOut = publish.PublishResult{Outcome: config.OutcomeConflicted}
	for range 2 {
		if got := r.do(t, r.alice, "POST", wfPath("/publish"), "k1", publishBody); got.Status != http.StatusConflict {
			t.Fatalf("conflict %d %s", got.Status, got.Body)
		}
	}
	if r.runs("publish") != 1 {
		t.Fatalf("runs %d", r.runs("publish"))
	}
	r.l.pubOut = publish.PublishResult{Outcome: config.OutcomePublished, Number: 4}
	if got := r.do(t, r.alice, "POST", wfPath("/publish"), "k2", publishBody); got.Status != 200 || r.runs("publish") != 2 {
		t.Fatalf("new key %d %s runs %d", got.Status, got.Body, r.runs("publish"))
	}
}
