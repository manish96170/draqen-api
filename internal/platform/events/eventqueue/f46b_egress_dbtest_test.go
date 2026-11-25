//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
	"github.com/manish96170/draqen-api/internal/platform/ids"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// A webhook-like consumer: it sends content outside, so it implements EgressConsumer and its hook decides include_restricted.
type hook struct {
	*probe
	include bool
	sees    map[uuid.UUID]bool
}

func (h *hook) Queue() string { return "events-webhooks" }
func (h *hook) EgressPolicy(context.Context, events.Envelope) (events.EgressPolicy, error) {
	return events.EgressPolicy{IncludeRestricted: h.include, CanSee: func(l uuid.UUID) bool { return h.sees[l] }}, nil
}

func emitIssue(t *testing.T, e env, ws uuid.UUID, c *events.EventCtx) {
	t.Helper()
	cat := func(ty string) (events.CatEvent, bool) {
		return events.CatEvent{Type: ty, Visibility: "customer", Idempotency: "V", Ordering: "I", Topics: []string{"events-webhooks"}}, ty == "issue.updated"
	}
	ctx := events.WithDeps(reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws, UserID: uuid.New(), MemberType: "internal", ActorType: "user"}), events.Deps{Catalogue: cat})
	id, v := ids.New(), 3
	err := e.open(t).WithTx(ctx, db.TxOptions{Workspace: ws}, func(ctx context.Context, tx db.Tx) error {
		return events.Begin(ctx, tx, events.UnitOpts{}).Emit(ctx, events.Event{Type: "issue.updated", Entity: events.EntityRef{Type: "issue", ID: id, Version: &v},
			Scope: events.Scope{IssueID: id}, Audience: events.Audience{Internal: true}, Payload: map[string]any{"v": 1, "title": marker},
			IdempotencyKey: events.IKVersion(id, v), Ctx: c})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// End to end with the real emitter and the real tables: a restricted issue event reaches a hook only when the hook opted in and its enabler still
// sees the level; an issue event with no computed context is withheld from every hook (fail closed); an unrestricted one is delivered.
func TestF46bRestrictedIssueEventEndToEnd(t *testing.T) {
	e := startPG(t)
	ws, lvl := uuid.New(), uuid.New()
	emitIssue(t, e, ws, &events.EventCtx{SecurityLevelID: lvl, RefsSecurityLevelIDs: []uuid.UUID{lvl}}) // sync 1: restricted
	emitIssue(t, e, ws, &events.EventCtx{})                                                             // sync 2: closure computed, unrestricted
	emitIssue(t, e, ws, nil)                                                                            // sync 3: no context
	p := &recPub{}
	if n, err := newRelay(t, e, p, nil).Sweep(context.Background(), 0); err != nil || n != 3 {
		t.Fatalf("relayed %d err %v", n, err)
	}
	var raw []byte
	if err := e.admin.QueryRow(context.Background(), "SELECT envelope FROM outbox WHERE sync_id = 1").Scan(&raw); err != nil || !strings.Contains(string(raw), lvl.String()) {
		t.Fatalf("the emitter did not write ctx.security_level_id: %v %s", err, raw)
	}
	for name, c := range map[string]struct {
		h    *hook
		want [3]bool
	}{
		"no opt-in":           {&hook{probe: &probe{name: "a"}, sees: map[uuid.UUID]bool{lvl: true}}, [3]bool{false, true, false}},
		"opt-in, level seen":  {&hook{probe: &probe{name: "b"}, include: true, sees: map[uuid.UUID]bool{lvl: true}}, [3]bool{true, true, false}},
		"opt-in, level lost":  {&hook{probe: &probe{name: "c"}, include: true}, [3]bool{false, true, false}},
		"no opt-in, sees all": {&hook{probe: &probe{name: "d"}, sees: map[uuid.UUID]bool{lvl: true}}, [3]bool{false, true, false}},
	} {
		d := dispatcher(t, e, nil, c.h)
		idx := map[uuid.UUID]int{}
		for i := 0; i < 3; i++ {
			id, ref := refUpdated(t, e, i+1, ws)
			idx[id] = i
			if err := d.Deliver(context.Background(), "events-webhooks", ws, events.DispatchKind, ref); err != nil {
				t.Fatalf("%s sync %d: %v", name, i+1, err)
			}
		}
		var got [3]bool
		for _, env := range c.h.envs {
			got[idx[env.ID]] = true
		}
		if got != c.want {
			t.Errorf("%s: delivered %v, want %v", name, got, c.want)
		}
	}
}

func refUpdated(t *testing.T, e env, sync int, ws uuid.UUID) (uuid.UUID, []byte) {
	t.Helper()
	var id uuid.UUID
	var at time.Time
	if err := e.admin.QueryRow(context.Background(), "SELECT id, created_at FROM outbox WHERE workspace_id = $1 AND sync_id = $2", ws, sync).Scan(&id, &at); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"v": 1, "outbox_id": id, "created_at": at, "type": "issue.updated"})
	return id, b
}
