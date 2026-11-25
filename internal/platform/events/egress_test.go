package events

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/objectstore"
)

func TestAllowEgressFailsClosed(t *testing.T) {
	l, other := uuid.New(), uuid.New()
	issue := Envelope{Entity: EntityRef{Type: "issue"}}
	withCtx := func(e Envelope, lvl *uuid.UUID, refs ...uuid.UUID) Envelope {
		e.Meta.Ctx = EnvCtx{Present: true, SecurityLevelID: lvl, RefsSecurityLevelIDs: refs}
		return e
	}
	all := EgressPolicy{IncludeRestricted: true, CanSee: func(uuid.UUID) bool { return true }}
	onlyOther := EgressPolicy{IncludeRestricted: true, CanSee: func(x uuid.UUID) bool { return x == other }}
	upd := withCtx(issue, nil)
	upd.Meta.UpdatedFrom = json.RawMessage(`{"security_level_id":"` + l.String() + `"}`)
	bad := withCtx(issue, nil)
	bad.Meta.UpdatedFrom = json.RawMessage(`[`)
	for name, c := range map[string]struct {
		e    Envelope
		p    EgressPolicy
		deny bool
	}{
		"issue without ctx":            {issue, all, true},
		"non-issue without ctx":        {Envelope{Entity: EntityRef{Type: "role"}}, EgressPolicy{}, false},
		"scope issue without ctx":      {Envelope{Entity: EntityRef{Type: "comment"}, Meta: EnvelopeMeta{Scope: Scope{IssueID: uuid.New()}}}, all, true},
		"unrestricted":                 {withCtx(issue, nil), EgressPolicy{}, false},
		"restricted, no opt-in":        {withCtx(issue, &l, l), EgressPolicy{CanSee: func(uuid.UUID) bool { return true }}, true},
		"restricted, opt-in, seen":     {withCtx(issue, &l, l), all, false},
		"one of several refs unseen":   {withCtx(issue, &l, l, other), onlyOther, true},
		"opt-in without CanSee":        {withCtx(issue, &l, l), EgressPolicy{IncludeRestricted: true}, true},
		"refs without strictest level": {withCtx(issue, nil, l), EgressPolicy{}, true},
		"updated_from level unseen":    {upd, onlyOther, true},
		"updated_from malformed":       {bad, all, true},
	} {
		if err := c.e.AllowEgress(c.p); (err != nil) != c.deny {
			t.Errorf("%s: err=%v, deny want %v", name, err, c.deny)
		}
	}
}

func TestCheckCtxRefusesAmbiguousContext(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	for name, c := range map[string]*EventCtx{"refs without level": {RefsSecurityLevelIDs: []uuid.UUID{a}}, "level not in refs": {SecurityLevelID: b, RefsSecurityLevelIDs: []uuid.UUID{a}},
		"nil ref": {SecurityLevelID: a, RefsSecurityLevelIDs: []uuid.UUID{uuid.Nil}}} {
		if checkCtx(c) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if checkCtx(nil) != nil || checkCtx(&EventCtx{}) != nil || checkCtx(&EventCtx{SecurityLevelID: a, RefsSecurityLevelIDs: []uuid.UUID{a, b}}) != nil {
		t.Fatal("a valid context was refused")
	}
	if ctxWireOf(nil) != nil || ctxWireOf(&EventCtx{}).Level != nil {
		t.Fatal("wire form")
	}
}

func TestStorePayloadResolverIsTenantBound(t *testing.T) {
	f, err := objectstore.NewFake(clock.Fake(at0), ports.NewCaps(nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	key := "_system/outbox/" + ws1.String() + "/2026-11-24/x.json"
	if _, err := f.Put(context.Background(), objectstore.Files, key, bytes.NewReader([]byte(`{"v":1,"big":true}`)), objectstore.PutOpts{}); err != nil {
		t.Fatal(err)
	}
	res := StorePayloadResolver(f)
	if b, err := res(context.Background(), ws1, key); err != nil || string(b) != `{"v":1,"big":true}` {
		t.Fatalf("%s %v", b, err)
	}
	if _, err := res(context.Background(), ws2, key); !IsPermanent(err) {
		t.Fatalf("foreign workspace: %v", err)
	}
	if _, err := res(context.Background(), ws1, "_system/outbox/"+ws1.String()+"/../"+ws2.String()+"/x"); !IsPermanent(err) {
		t.Fatalf("traversal: %v", err)
	}
	if _, err := res(context.Background(), ws1, "_system/outbox/"+ws1.String()+"/missing.json"); !errors.Is(err, ErrPayloadGone) {
		t.Fatalf("absent: %v", err)
	}
}
