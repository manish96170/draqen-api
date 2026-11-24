package ratelimit

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

func TestUsageRowsFlushedWithThrottledAndErrors(t *testing.T) {
	var ran bool
	r := newRig(t, func(c *Config) { c.Defaults = map[SubjectKind]Limits{"user": {2, 3_000_000}} }, okHandler(&ran), GateOptions{})
	for i := 0; i < 3; i++ {
		r.call(listRoute, "first=10", keyActor, 0)
	}
	if err := r.e.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.st.rows) != 1 {
		t.Fatalf("%+v", r.st.rows)
	}
	row := r.st.rows[0]
	if row.Workspace != wsA || row.Requests != 3 || row.Throttled != 1 || row.Cost != 60 || row.MaxCost != 30 || row.CredKind != "api_key" ||
		row.Endpoint != "GET /v1/issues" || !row.Hour.Equal(t0.Truncate(3600e9)) {
		t.Fatalf("%+v", row)
	}
}

func TestUsageBufferFullDropsWithCounter(t *testing.T) {
	clk := clock.Fake(t0)
	m := &counter{}
	e := newEngine(t, clk, newMem(clk), func(c *Config) { c.MaxUsageRows = 2; c.Metrics = m })
	for i := 0; i < 5; i++ {
		e.Record(UsageEvent{Workspace: wsA, CredKind: "api_key", Endpoint: "GET /v1/e" + string(rune('a'+i)), Cost: 1, Status: 200})
	}
	if e.Dropped() != 3 || m.get("ratelimit.usage_dropped") != 3 {
		t.Fatalf("dropped %d", e.Dropped())
	}
	e.Record(UsageEvent{Endpoint: "no workspace"})
	if e.Dropped() != 3 {
		t.Fatal("workspace-less rows are ignored, not counted")
	}
}

func TestSubjectOf(t *testing.T) {
	app, grant := uuid.New(), uuid.New()
	cases := []struct {
		name string
		a    reqctx.Actor
		want Subject
	}{
		{"key", keyActor, Subject{"user", userU.String(), wsA, keyActor.ActorID.String()}},
		{"app user", reqctx.Actor{WorkspaceID: wsA, ActorID: app, UserID: userU, ActorType: "app", Credential: reqctx.Credential{Kind: "api_key"}}, Subject{"app_user", app.String(), wsA, app.String()}},
		{"oauth", reqctx.Actor{WorkspaceID: wsA, UserID: userU, Credential: reqctx.Credential{Kind: "oauth", ID: grant.String()}}, Subject{"oauth_app", grant.String() + ":" + userU.String(), wsA, ""}},
		{"session", reqctx.Actor{WorkspaceID: wsA, UserID: userU, Credential: reqctx.Credential{Kind: "session"}}, Subject{"ui", userU.String(), wsA, ""}},
		{"anonymous", reqctx.Actor{}, Subject{"ip", "203.0.113.7", uuid.Nil, ""}},
		{"share link without user", reqctx.Actor{WorkspaceID: wsA, Credential: reqctx.Credential{Kind: "share_link"}}, Subject{"ip", "203.0.113.7", uuid.Nil, ""}},
	}
	for _, c := range cases {
		if got := SubjectOf(&router.Request{Actor: c.a, Meta: &reqctx.Meta{IP: "203.0.113.7"}}); got != c.want {
			t.Errorf("%s: %+v want %+v", c.name, got, c.want)
		}
	}
	if got := SubjectOf(&router.Request{}); got.ID != "unknown" {
		t.Fatalf("no IP is the shared restrictive bucket: %+v", got)
	}
}
