package fieldshttp_test

import (
	"net/http"
	"strings"
	"testing"
)

const publishPath = "/v1/field-configs/publish"
const publishBody = `{"expected_draft_version":1,"comment":"c"}`

// A retry of a publish after a lost response returns the original 200 and the handler runs once, so the published version is not incremented twice.
func TestPublishRetryReplaysTheOriginalAnswer(t *testing.T) {
	r := newReplayRig(t)
	first := r.do(t, r.alice, http.MethodPost, publishPath, "k1", publishBody)
	second := r.do(t, r.alice, http.MethodPost, publishPath, "k1", publishBody)
	if first.Status != 200 || second.Status != 200 || string(second.Body) != string(first.Body) || second.Header.Get("Idempotent-Replay") != "true" {
		t.Fatalf("first %d %s, replay %d %s %v", first.Status, first.Body, second.Status, second.Body, second.Header)
	}
	if r.runs["publishFieldConfigDraft"] != 1 {
		t.Fatalf("runs = %d: the replay must not publish again", r.runs["publishFieldConfigDraft"])
	}
}

func TestPublishSameKeyDifferentBodyIsRefused(t *testing.T) {
	r := newReplayRig(t)
	r.do(t, r.alice, http.MethodPost, publishPath, "k1", publishBody)
	req, _ := http.NewRequest(http.MethodPost, r.s.URL+publishPath, strings.NewReader(`{"expected_draft_version":2}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "k1")
	req.Header.Set("Authorization", r.alice.Token)
	req.Header.Set("X-Draqen-Workspace", "alpha")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusConflict && resp.StatusCode != http.StatusUnprocessableEntity || r.runs["publishFieldConfigDraft"] != 1 {
		t.Fatalf("status %d runs %d", resp.StatusCode, r.runs["publishFieldConfigDraft"])
	}
}

func TestPublishOtherActorNeverReplays(t *testing.T) {
	r := newReplayRig(t)
	r.do(t, r.alice, http.MethodPost, publishPath, "k1", publishBody)
	got := r.do(t, r.bob, http.MethodPost, publishPath, "k1", publishBody)
	if got.Header.Get("Idempotent-Replay") != "" || r.runs["publishFieldConfigDraft"] != 2 {
		t.Fatalf("bob replayed alice: %d runs %d", got.Status, r.runs["publishFieldConfigDraft"])
	}
}

func TestPublishReplayAfterRevocationIsRefused(t *testing.T) {
	r := newReplayRig(t)
	r.do(t, r.alice, http.MethodPost, publishPath, "k1", publishBody)
	r.g.deny[r.alice.Actor.UserID.String()] = true
	r.g.take()
	got := r.do(t, r.alice, http.MethodPost, publishPath, "k1", publishBody)
	if got.Status != http.StatusForbidden && got.Status != http.StatusNotFound {
		t.Fatalf("revoked caller got %d %s", got.Status, got.Body)
	}
	if a := r.g.take(); len(a) != 1 || a[0] != "field.config.publish" || r.runs["publishFieldConfigDraft"] != 1 {
		t.Fatalf("replay asked %v runs %d", a, r.runs["publishFieldConfigDraft"])
	}
}
