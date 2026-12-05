package config

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

func scopeOf(s Subject) (string, any) {
	if s.ID == uuid.Nil {
		return "workspace", nil
	}
	return s.Domain, s.ID
}

// emitDiscarded stages config_draft.discarded (catalogue 3.22: kind, scope_type, scope_id?; audited, no change_log row).
func emitDiscarded(ctx context.Context, tx db.Tx, d *draftRow) error {
	s := d.subjectOf()
	st, sid := scopeOf(s)
	ent := events.EntityRef{Type: "config_draft", ID: d.id}
	return events.From(tx).Emit(ctx, events.Event{
		Type: "config_draft.discarded", Entity: ent, Payload: map[string]any{"v": 1, "kind": s.Domain, "scope_type": st, "scope_id": sid},
		IdempotencyKey: events.IKVersion(d.id, d.version+1),
		Audit:          &events.AuditRow{Action: "config_draft.discarded", Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "config"}},
	})
}

type published struct {
	typ      string // config_version.published or config_version.restored
	id       uuid.UUID
	subject  Subject
	number   int
	previous uuid.UUID
	summary  struct{ Added, Changed, Removed int }
	warnings int
}

// emitPublished stages the version event of a publish or restore (03 3.33): audited, a change_log row on the sys channel (catalogue consumers CI RT AU).
func emitPublished(ctx context.Context, tx db.Tx, p published) error {
	st, sid := scopeOf(p.subject)
	n := p.number
	v := map[string]any{
		"id": p.id, "kind": p.subject.Domain, "scope_type": st, "scope_id": sid, "number": p.number, "previous_version_id": nilIfZero(p.previous),
		"diff_summary":        map[string]int{"added": p.summary.Added, "changed": p.summary.Changed, "removed": p.summary.Removed},
		"validation_warnings": p.warnings,
	}
	ent := events.EntityRef{Type: "config_version", ID: p.id, Version: &n}
	return events.From(tx).Emit(ctx, events.Event{
		Type: p.typ, Entity: ent, Payload: map[string]any{"v": 1, "version": v}, IdempotencyKey: events.IKVersion(p.id, p.number),
		Audit:  &events.AuditRow{Action: p.typ, Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "config"}},
		Change: &events.ChangeSpec{EntityType: "config_version", Action: "create", Channels: []string{"sys"}},
	})
}
