package events

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func TestEmitRejects(t *testing.T) {
	id := newID()
	mut := func(f func(*Event)) Event { e := evt("issue.created", id); f(&e); return e }
	cases := []struct {
		name string
		ev   Event
		want error
	}{
		{"unknown type", mut(func(e *Event) { e.Type = "issue.exploded" }), ErrUnknownType},
		{"missing IK", mut(func(e *Event) { e.IdempotencyKey = "" }), ErrMissingIK},
		{"blank IK", mut(func(e *Event) { e.IdempotencyKey = "  " }), ErrMissingIK},
		{"IK too long", mut(func(e *Event) { e.IdempotencyKey = strings.Repeat("a", 300) }), ErrMissingIK},
		{"IK control char", mut(func(e *Event) { e.IdempotencyKey = "a\nb" }), ErrMissingIK},
		{"AU without audit", evt("role.published", id), ErrAuditRequired},
		{"no entity", mut(func(e *Event) { e.Entity = EntityRef{} }), ErrInvalid},
		{"customer vis on internal type", evtVis("comment.created", id, "customer"), ErrInvalid},
		{"unknown visibility", mut(func(e *Event) { e.Visibility = "public" }), ErrInvalid},
		{"customer without audience", mut(func(e *Event) { e.Audience = Audience{} }), ErrInvalid},
		{"payload without v", mut(func(e *Event) { e.Payload = map[string]any{"x": 1} }), ErrNoPayloadV},
		{"payload nil", mut(func(e *Event) { e.Payload = nil }), ErrNoPayloadV},
		{"payload not object", mut(func(e *Event) { e.Payload = []int{1} }), ErrNoPayloadV},
		{"payload v null", mut(func(e *Event) { e.Payload = map[string]any{"v": nil} }), ErrNoPayloadV},
		{"bad suppress", mut(func(e *Event) { e.Suppress = []string{"everything"} }), ErrInvalid},
		{"bad change action", mut(func(e *Event) { e.Change = &ChangeSpec{EntityType: "Issue", Action: "revoke"} }), ErrInvalid},
		{"empty change entity", mut(func(e *Event) { e.Change = &ChangeSpec{Action: "update"} }), ErrInvalid},
		{"bad channel", mut(func(e *Event) {
			e.Change = &ChangeSpec{EntityType: "Issue", Action: "update", Channels: []string{"all"}}
		}), ErrInvalid},
		{"ordering scope missing", mut(func(e *Event) { e.Scope = Scope{} }), ErrInvalid},
		{"issue row without sink", mut(func(e *Event) { e.Issue = &IssueEventRow{IssueID: id, Kind: "k"} }), ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &rec{}
			ctx := ctxFor(ws1, deps())
			u := Begin(ctx, r, UnitOpts{})
			if err := u.Emit(ctx, c.ev); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if err := u.Flush(ctx); err != nil || len(r.Trace) != 0 {
				t.Fatalf("a rejected event must stage nothing: %v %v", err, r.Trace)
			}
		})
	}
}

func evtVis(typ string, id uuid.UUID, vis string) Event {
	e := evt(typ, id)
	e.Visibility = vis
	return e
}

func TestWorkspaceTrust(t *testing.T) {
	id := newID()
	r := &rec{}
	// opts workspace differs from the transaction workspace
	ctx := ctxFor(ws1, deps())
	if err := Begin(ctx, r, UnitOpts{Workspace: ws2}).Emit(ctx, evt("issue.created", id)); !errors.Is(err, ErrForeignWorkspace) {
		t.Fatalf("foreign opts: %v", err)
	}
	// no transaction context at all
	bare := WithDeps(reqctx.WithActor(context.Background(), reqctx.Actor{WorkspaceID: ws1}), deps())
	if err := Begin(bare, &rec{}, UnitOpts{}).Emit(bare, evt("issue.created", id)); !errors.Is(err, ErrNoTxContext) {
		t.Fatalf("no tx ctx: %v", err)
	}
	// transaction without a workspace (instance level) is refused
	nilws := db.WithTxInfo(WithDeps(context.Background(), deps()), db.TxInfo{})
	if err := Begin(nilws, &rec{}, UnitOpts{}).Emit(nilws, evt("issue.created", id)); !errors.Is(err, ErrForeignWorkspace) {
		t.Fatalf("nil workspace: %v", err)
	}
	// matching explicit workspace is fine
	if err := Begin(ctx, &rec{}, UnitOpts{Workspace: ws1}).Emit(ctx, evt("issue.created", id)); err != nil {
		t.Fatal(err)
	}
}

func TestZeroDepsFailClosed(t *testing.T) {
	ctx := ctxFor(ws1, Deps{})
	r := &rec{}
	if err := Begin(ctx, r, UnitOpts{}).Emit(ctx, evt("issue.created", newID())); !errors.Is(err, ErrNoCatalogue) {
		t.Fatalf("%v", err)
	}
	if err := Begin(ctx, r, UnitOpts{}).AuditOnly(ctx, AuditRow{Action: "security.override_used"}); !errors.Is(err, ErrNoCatalogue) {
		t.Fatalf("%v", err)
	}
	if err := Begin(ctx, nil, UnitOpts{}).Emit(ctx, evt("issue.created", newID())); err == nil {
		t.Fatal("nil tx accepted")
	}
	if err := (&Unit{}).Emit(ctx, evt("issue.created", newID())); err == nil {
		t.Fatal("zero Unit accepted")
	}
}

func TestChainLimits(t *testing.T) {
	r := &rec{}
	ctx := ctxFor(ws1, deps())
	for name, m := range map[string]*reqctx.Meta{
		"depth 11":   {ChainDepth: 11, Origin: reqctx.Origin{Type: "api"}},
		"bad origin": {Origin: reqctx.Origin{Type: "carrier-pigeon"}},
		"negative":   {ChainDepth: -1, Origin: reqctx.Origin{Type: "api"}},
		"11 rules":   {ChainRules: make([]uuid.UUID, 11), Origin: reqctx.Origin{Type: "api"}},
	} {
		c := reqctx.WithMeta(ctx, m)
		if err := Begin(c, r, UnitOpts{}).Emit(c, evt("issue.created", newID())); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	c := reqctx.WithMeta(ctx, &reqctx.Meta{ChainDepth: 10, Origin: reqctx.Origin{Type: "rule"}})
	if err := Begin(c, r, UnitOpts{}).Emit(c, evt("issue.created", newID())); err != nil {
		t.Fatalf("depth 10 is the cap: %v", err)
	}
}
