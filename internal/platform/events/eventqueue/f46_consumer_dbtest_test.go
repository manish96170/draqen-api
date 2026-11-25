//go:build dbtest

package eventqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/events"
)

type queueProbe struct {
	*probe
	queue string
}

func (q *queueProbe) Queue() string { return q.queue }

func setEnv(t *testing.T, e env, ws uuid.UUID, path, val string) {
	t.Helper()
	if _, err := e.admin.Exec(context.Background(), `UPDATE outbox SET envelope=jsonb_set(envelope,$2::text[],$3::jsonb) WHERE workspace_id=$1`, ws, path, val); err != nil {
		t.Fatal(err)
	}
}

func deliver(t *testing.T, e env, ws uuid.UUID, queue string, cs ...events.Consumer) error {
	t.Helper()
	_, ref := refOf(t, e, 1, ws)
	return dispatcher(t, e, nil, cs...).Deliver(context.Background(), queue, ws, events.DispatchKind, ref)
}

// B01: the delivered envelope carries security context, visibility, audience, scope, suppress and the complete stored envelope.
func TestF46DeliveryCarriesSecurityMetadata(t *testing.T) {
	e := startPG(t)
	ws, lvl, other, issue := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-webhooks")
	setEnv(t, e, ws, "{ctx}", `{"security_level_id":"`+lvl.String()+`","refs_security_level_ids":["`+lvl.String()+`","`+other.String()+`"]}`)
	setEnv(t, e, ws, "{scope}", `{"issue_id":"`+issue.String()+`"}`)
	setEnv(t, e, ws, "{visibility}", `"customer"`)
	setEnv(t, e, ws, "{audience}", `{"internal":false,"customer_ids":["`+other.String()+`"]}`)
	setEnv(t, e, ws, "{internal_fields}", `["note"]`)
	c := &queueProbe{&probe{name: "wh"}, "events-webhooks"}
	if err := deliver(t, e, ws, "events-webhooks", c); err != nil || len(c.envs) != 1 {
		t.Fatalf("err=%v handled=%d", err, len(c.envs))
	}
	m := c.envs[0].Meta
	if !m.Ctx.Present || m.Ctx.SecurityLevelID == nil || *m.Ctx.SecurityLevelID != lvl || len(m.Ctx.RefsSecurityLevelIDs) != 2 {
		t.Fatalf("ctx lost: %+v", m.Ctx)
	}
	if m.Visibility != "customer" || m.Audience.Internal || len(m.Audience.Customers) != 1 || m.Scope.IssueID != issue || len(m.InternalFields) != 1 || len(m.Raw) == 0 {
		t.Fatalf("metadata lost: %+v", m)
	}
}

func TestF46MalformedMetadataFailsClosed(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-rules")
	setEnv(t, e, ws, "{suppress}", `["bogus"]`)
	c := &probe{name: "m"}
	if err := deliver(t, e, ws, "events-rules", c); !events.IsPermanent(err) || len(c.envs) != 0 {
		t.Fatalf("err=%v handled=%d", err, len(c.envs))
	}
}

// M01: every suppress value mutes its queue and no other.
func TestF46SuppressMutesItsQueueOnly(t *testing.T) {
	for val, queue := range map[string]string{"notifications": "events-notifications", "rules": "events-rules", "webhooks": "events-webhooks", "sla": "events-sla",
		"sync": "events-sync", "analytics": "events-analytics"} {
		e := startPG(t)
		ws := uuid.New()
		seed(t, e.admin, ws, 1, 1, queue, "events-index")
		setEnv(t, e, ws, "{suppress}", `["`+val+`"]`)
		muted, other := &queueProbe{&probe{name: "a"}, queue}, &queueProbe{&probe{name: "b"}, "events-index"}
		if err := deliver(t, e, ws, queue, muted); err != nil || len(muted.envs) != 0 {
			t.Fatalf("%s: err=%v handled=%d", val, err, len(muted.envs))
		}
		if err := deliver(t, e, ws, "events-index", other); err != nil || len(other.envs) != 1 {
			t.Fatalf("%s: unrelated queue: err=%v handled=%d", val, err, len(other.envs))
		}
	}
}

func TestF46DispatchRejectsUnroutedQueue(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-rules")
	c := &queueProbe{&probe{name: "w"}, "events-webhooks"}
	if err := deliver(t, e, ws, "events-webhooks", c); !events.IsPermanent(err) || len(c.envs) != 0 {
		t.Fatalf("err=%v handled=%d", err, len(c.envs))
	}
}

// M02: a spilled payload is resolved before the handler runs, retried while unavailable, dead when erased, and never handed over as a placeholder.
func TestF46SpilledPayload(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-rules")
	setEnv(t, e, ws, "{payload}", `{"v":1}`)
	setEnv(t, e, ws, "{payload_ref}", `"obj-1"`)
	c := &probe{name: "s"}
	if err := deliver(t, e, ws, "events-rules", c); err == nil || events.IsPermanent(err) || len(c.envs) != 0 {
		t.Fatalf("no resolver: err=%v handled=%d", err, len(c.envs))
	}
	_, ref := refOf(t, e, 1, ws)
	run := func(res events.PayloadResolver) error {
		d, _ := events.NewDispatcher(events.DispatcherConfig{DB: e.open(t), Resolve: res, Registry: sealed(t, c)})
		return d.Deliver(context.Background(), "events-rules", ws, events.DispatchKind, ref)
	}
	if err := run(func(context.Context, uuid.UUID, string) (json.RawMessage, error) { return nil, errors.New(marker) }); err == nil || events.IsPermanent(err) || strings.Contains(err.Error(), marker) {
		t.Fatalf("unavailable: %v", err)
	}
	if err := run(func(context.Context, uuid.UUID, string) (json.RawMessage, error) { return nil, events.ErrPayloadGone }); !events.IsPermanent(err) {
		t.Fatalf("erased: %v", err)
	}
	if len(c.envs) != 0 {
		t.Fatal("handler ran without a payload")
	}
	if err := run(func(_ context.Context, w uuid.UUID, r string) (json.RawMessage, error) {
		if w != ws || r != "obj-1" {
			return nil, errors.New("wrong scope")
		}
		return json.RawMessage(`{"big":true}`), nil
	}); err != nil || len(c.envs) != 1 || string(c.envs[0].Payload) != `{"big":true}` || c.envs[0].Meta.PayloadRef != "obj-1" {
		t.Fatalf("resolved: err=%v handled=%d", err, len(c.envs))
	}
}

// M07: a marker-bearing handler error does not reach the caller's error text, and a permanent handler error stays permanent.
func TestF46HandlerErrorDoesNotExposePayload(t *testing.T) {
	e := startPG(t)
	ws := uuid.New()
	seed(t, e.admin, ws, 1, 1, "events-rules")
	cause := errors.New(marker)
	err := deliver(t, e, ws, "events-rules", &probe{name: "x", fail: cause})
	if err == nil || strings.Contains(err.Error(), marker) || events.IsPermanent(err) || errors.Is(err, cause) || errors.Unwrap(err) != nil {
		t.Fatalf("transient: %v", err)
	}
	err = deliver(t, e, ws, "events-rules", &probe{name: "y", fail: errors.Join(events.ErrPermanent, errors.New(marker))})
	if !events.IsPermanent(err) || strings.Contains(err.Error(), marker) {
		t.Fatalf("permanent: %v", err)
	}
}
