package fieldshttp_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

// A retry after a lost response returns the original 200, not 409 from the incremented expected_version, and the handler runs once.
func TestPutOptionsRetryReplaysTheOriginal200(t *testing.T) {
	r := newReplayRig(t)
	first := r.put(t, r.alice, "k1", optBody)
	if first.Status != 200 {
		t.Fatalf("first %d %s", first.Status, first.Body)
	}
	second := r.put(t, r.alice, "k1", optBody)
	if second.Status != 200 || string(second.Body) != string(first.Body) || second.Header.Get("Idempotent-Replay") != "true" {
		t.Fatalf("replay %d %s %v", second.Status, second.Body, second.Header)
	}
	if r.runs["putFieldOptions"] != 1 || r.ver != 2 {
		t.Fatalf("runs=%d version=%d: replay must not execute again", r.runs["putFieldOptions"], r.ver)
	}
	if fresh := r.put(t, r.alice, "k2", optBody); fresh.Status != http.StatusConflict {
		t.Fatalf("a new key with the stale version is a 409, got %d", fresh.Status)
	}
}

func TestSameKeyDifferentBodyIsRefused(t *testing.T) {
	r := newReplayRig(t)
	r.put(t, r.alice, "k1", optBody)
	req, _ := http.NewRequest(http.MethodPut, r.s.URL+"/v1/fields/018f3a52-6c1d-7b2e-9a40-3d5f7e1c2b91/options", strings.NewReader(`{"expected_version":1,"options":[{"x":1}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "k1")
	req.Header.Set("Authorization", r.alice.Token)
	req.Header.Set("X-Draqen-Workspace", "alpha")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	got := testkit.Result{Status: resp.StatusCode}
	if got.Status != http.StatusConflict && got.Status != http.StatusUnprocessableEntity || r.runs["putFieldOptions"] != 1 {
		t.Fatalf("status %d runs %d", got.Status, r.runs["putFieldOptions"])
	}
}

func TestOtherActorNeverReplays(t *testing.T) {
	r := newReplayRig(t)
	r.put(t, r.alice, "k1", optBody)
	got := r.put(t, r.bob, "k1", optBody)
	if got.Status == 200 && got.Header.Get("Idempotent-Replay") != "" {
		t.Fatalf("bob replayed alice's response")
	}
	if r.runs["putFieldOptions"] != 2 {
		t.Fatalf("bob must execute his own request, runs=%d", r.runs["putFieldOptions"])
	}
}

func TestReplayAfterRevocationIsRefused(t *testing.T) {
	r := newReplayRig(t)
	r.put(t, r.alice, "k1", optBody)
	r.g.deny[r.alice.Actor.UserID.String()] = true
	r.g.take()
	got := r.put(t, r.alice, "k1", optBody)
	if got.Status != http.StatusForbidden && got.Status != http.StatusNotFound {
		t.Fatalf("revoked caller got %d %s", got.Status, got.Body)
	}
	if r.runs["putFieldOptions"] != 1 {
		t.Fatalf("runs %d", r.runs["putFieldOptions"])
	}
	if a := r.g.take(); len(a) != 1 || a[0] != "field.definition.manage" {
		t.Fatalf("replay asked %v", a)
	}
}
