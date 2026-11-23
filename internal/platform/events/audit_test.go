package events

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestAuditWrittenAtStageBeforeAllocation(t *testing.T) {
	r, id := &rec{}, newID()
	ctx := ctxFor(ws1, deps())
	u := Begin(ctx, r, UnitOpts{})
	e := evt("role.published", id)
	e.Audit = &AuditRow{Level: "security", Details: map[string]any{"role": "x"}, Target: EntityRef{Type: "role", ID: id}}
	if err := u.Emit(ctx, e); err != nil {
		t.Fatal(err)
	}
	if len(r.Trace) != 1 || r.Trace[0] != "audit" {
		t.Fatalf("audit must be written at Emit, nothing else yet: %v", r.Trace)
	}
	args := r.of("audit")[0].Args
	if args[0] != "role.published" || args[1] != "security" || args[2] != "success" || args[4] != id || !strings.Contains(args[5].(string), `"v":1`) {
		t.Fatalf("%v", args)
	}
	_, _ = u.Seal(ctx)
	if got := strings.Join(r.Trace, ","); got != "audit,alloc,outbox" {
		t.Fatalf("lock order broken: %s", got)
	}
	if e.Audit.Details["v"] != nil {
		t.Fatal("the caller's details map was modified")
	}
}

func TestAuditClosedLists(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	for name, a := range map[string]AuditRow{
		"empty action":   {},
		"unknown action": {Action: "nope.nope"},
		"bad level":      {Action: "security.override_used", Level: "debug"},
		"bad outcome":    {Action: "security.override_used", Outcome: "maybe"},
		"unmarshalable":  {Action: "security.override_used", Details: map[string]any{"c": make(chan int)}},
	} {
		if err := Begin(ctx, &rec{}, UnitOpts{}).AuditOnly(ctx, a); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	e := evt("role.published", newID())
	e.Audit = &AuditRow{Action: "other.type"}
	if err := Begin(ctx, &rec{}, UnitOpts{}).Emit(ctx, e); !errors.Is(err, ErrInvalid) {
		t.Fatalf("audit action must equal the event type: %v", err)
	}
}

func TestDatabaseErrorTextNeverLeaks(t *testing.T) {
	ctx := ctxFor(ws1, deps())
	for _, kind := range []string{"audit", "alloc", "outbox"} {
		r := &rec{FailOn: kind}
		u := Begin(ctx, r, UnitOpts{})
		e := evt("role.published", newID())
		e.Audit = &AuditRow{}
		e.Payload = map[string]any{"v": 1, "token": "payload-secret-abc"}
		err := u.Emit(ctx, e)
		if err == nil {
			_, err = u.Seal(ctx)
		}
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", kind, err)
		}
	}
	// validation errors never echo payload, key or details
	bad := evt("issue.created", newID())
	bad.Payload = map[string]any{"token": "payload-secret-abc"}
	bad.IdempotencyKey = ""
	for _, f := range []func(*Event){func(e *Event) {}, func(e *Event) { e.IdempotencyKey = "k-payload-secret-abc"; e.Suppress = []string{"payload-secret-abc"} }} {
		e := bad
		f(&e)
		if err := Begin(ctx, &rec{}, UnitOpts{}).Emit(ctx, e); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%v", err)
		}
	}
}

func TestDuplicateKeyMapsToSentinelWithoutDetail(t *testing.T) {
	pe := &pgconn.PgError{Code: "23505", Detail: "Key (idempotency_key)=(secret-detail) already exists"}
	err := failure("seal", pe)
	if !errors.Is(err, ErrDuplicateEvent) || strings.Contains(err.Error(), "secret-detail") {
		t.Fatalf("%v", err)
	}
	var got *pgconn.PgError
	if !errors.As(err, &got) {
		t.Fatal("cause must stay reachable")
	}
	if errors.Is(failure("seal", errors.New("x")), ErrDuplicateEvent) {
		t.Fatal("only 23505")
	}
	_ = context.Background()
}
