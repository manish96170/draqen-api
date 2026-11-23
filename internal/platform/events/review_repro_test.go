package events

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestOneUnitPerTransaction(t *testing.T) {
	ctx := ctxFor(ws1, Deps{Catalogue: cat})
	tx := &rec{}
	first := Begin(ctx, tx, UnitOpts{})
	second := Begin(ctx, tx, UnitOpts{})
	if err := first.Emit(ctx, evt("issue.created", newID())); err != nil {
		t.Fatal(err)
	}
	if _, err := first.Seal(ctx); err != nil {
		t.Fatal(err)
	}
	e := evt("role.published", newID())
	e.Audit = &AuditRow{}
	if err := second.Emit(ctx, e); err == nil {
		t.Fatalf("second unit accepted audit after first unit sealed; trace=%v", tx.Trace)
	}
}

func TestEnvelopeSizeBound(t *testing.T) {
	ctx := ctxFor(ws1, Deps{Catalogue: cat})
	tx := &rec{}
	u := Begin(ctx, tx, UnitOpts{})
	e := evt("issue.created", newID())
	e.Entity.Key = strings.Repeat("x", MaxPayloadBytes)
	if err := u.Emit(ctx, e); err != nil {
		return
	}
	if _, err := u.Seal(ctx); err != nil {
		return
	}
	rows := tx.of("outbox")
	var wire json.RawMessage = []byte(rows[0].Args[10].(string))
	if len(wire) > MaxPayloadBytes {
		t.Fatalf("stored envelope is %d bytes (> %d)", len(wire), MaxPayloadBytes)
	}
}
