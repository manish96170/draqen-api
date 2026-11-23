package events

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestEnvelopeShape(t *testing.T) {
	id, actor, team := newID(), newID(), newID()
	r := &rec{Next: 40}
	ctx := ctxFor(ws1, deps())
	ctx = reqctx.WithActor(ctx, reqctx.Actor{WorkspaceID: ws1, UserID: actor, ActorID: actor, MemberType: "internal", ActorType: "user"})
	ctx = reqctx.WithMeta(ctx, &reqctx.Meta{RequestID: "req-1", Origin: reqctx.Origin{Type: "api", Client: "sdk"}, Suppress: []string{"webhooks"}, Clock: clock.Fake(at0)})
	ctx = clock.WithContext(ctx, clock.Fake(at0))
	u := Begin(ctx, r, UnitOpts{})
	e := evt("issue.created", id)
	e.Scope.TeamID = team
	e.Suppress = []string{"rules", "webhooks"}
	e.UpdatedFrom = map[string]any{"status": "a"}
	e.InternalFields = []string{"/secret"}
	e.IdempotencyKey = IKSync(0, 2)
	if err := u.Emit(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := u.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	row := r.of("outbox")[0].Args
	var env map[string]any
	if err := json.Unmarshal([]byte(row[10].(string)), &env); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]any{"schema_version": float64(1), "type": "issue.created", "workspace_id": ws1.String(), "sync_id": float64(41), "seq": float64(0),
		"depth": float64(0), "visibility": "customer", "idempotency_key": "issue.created:41:2", "request_id": "req-1", "occurred_at": at0.Format(time.RFC3339Nano)} {
		if env[k] != want {
			t.Errorf("%s = %v, want %v", k, env[k], want)
		}
	}
	if env["actor"].(map[string]any)["id"] != actor.String() || env["origin"].(map[string]any)["type"] != "api" ||
		env["scope"].(map[string]any)["team_id"] != team.String() || env["payload"].(map[string]any)["v"] != float64(1) {
		t.Fatalf("%v", env)
	}
	if s := env["suppress"].([]any); len(s) != 2 || s[0] != "rules" || s[1] != "webhooks" {
		t.Fatalf("suppress %v", s)
	}
	for _, k := range []string{"id", "chain_id"} {
		if _, err := uuid.Parse(env[k].(string)); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	if row[8] != "issue:"+id.String() || row[12] != "issue.created:41:2" || row[5] != "issue.created" {
		t.Fatalf("columns %v %v", row[8], row[12])
	}
	if tp := row[9].([]string); len(tp) != 2 || tp[0] != "events-analytics" {
		t.Fatalf("topics %v", tp)
	}
	if env["chain_id"] == "" || env["updated_from"].(map[string]any)["status"] != "a" || env["internal_fields"].([]any)[0] != "/secret" {
		t.Fatal("chain, updated_from or internal_fields missing")
	}
}

func TestOrderingKeysAndTimerAndNoIK(t *testing.T) {
	r := &rec{}
	ctx := clock.WithContext(ctxFor(ws1, deps()), clock.Fake(at0))
	u := Begin(ctx, r, UnitOpts{})
	due := at0.Add(-72 * time.Hour)
	_ = u.Emit(ctx, Event{Type: "timer.fired", Entity: EntityRef{Type: "issue", ID: newID()}, Payload: map[string]any{"v": 1}, OccurredAt: due, IdempotencyKey: IKTimer(due, "sla")})
	_ = u.Emit(ctx, Event{Type: "system.note", Entity: EntityRef{Type: "x", ID: newID()}, Payload: map[string]any{"v": 1}})
	if _, err := u.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	rows := r.of("outbox")
	if rows[0].Args[1] != due || rows[0].Args[8] != "workspace:"+ws1.String() {
		t.Fatalf("timer event: created_at %v key %v", rows[0].Args[1], rows[0].Args[8])
	}
	if !strings.HasPrefix(rows[1].Args[8].(string), "none:") || !strings.HasPrefix(rows[1].Args[12].(string), "system.note:") {
		t.Fatalf("n/a event: %v %v", rows[1].Args[8], rows[1].Args[12])
	}
}

func TestIKConstructors(t *testing.T) {
	id := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	due := time.Unix(1_800_000_000, 0)
	for got, want := range map[string]string{
		IKVersion(id, 7):             id.String() + ":7",
		IKSync(9, 2):                 "9:2",
		IKSync(0, 2):                 SyncPlaceholder + ":2",
		IKExternal("gmail", "m-1"):   "gmail:m-1",
		IKTimer(due, "sla"):          "1800000000:sla",
		IKTimer(due, ""):             "1800000000",
		IKAudit("a", "b", "c"):       "a:b:c",
		IKAudit():                    "",
		fullIK("t.x", "t.x:already"): "t.x:already",
		fullIK("t.x", "n:1"):         "t.x:n:1",
	} {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestCallerMutationAfterEmitChangesNothing(t *testing.T) {
	r, id := &rec{}, newID()
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	cust, payload := []uuid.UUID{newID()}, map[string]any{"v": 1, "t": "before"}
	e := evt("issue.created", id)
	e.Audience, e.Payload, e.InternalFields = Audience{Customers: cust}, payload, []string{"/a"}
	e.Change = &ChangeSpec{EntityType: "Issue", Action: "create", Channels: []string{"ws"}}
	_ = u.Emit(ctx, e)
	cust[0], payload["t"], e.InternalFields[0], e.Change.Channels[0], *e.Entity.Version = uuid.Nil, "after", "/b", "sys", 99
	_, _ = u.Seal(ctx)
	env := r.of("outbox")[0].Args[10].(string)
	if strings.Contains(env, "after") || strings.Contains(env, uuid.Nil.String()) || strings.Contains(env, "/b") || strings.Contains(env, `"version":99`) {
		t.Fatalf("aliasing: %s", env)
	}
	if ch := r.of("change")[0].Args[8].([]string); ch[0] != "ws" {
		t.Fatalf("channels %v", ch)
	}
}
