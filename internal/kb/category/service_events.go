// kb:authoring

package category

import (
	"context"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Catalogue names (events.md 3.11); `kb_category.updated` also carries move, path rewrite and audience changes (F13 5.1).
const (
	evCreated = "kb_category.created"
	evUpdated = "kb_category.updated"
	evDeleted = "kb_category.deleted"
)

// EntityType is the change_log and outbox entity type of a category.
const EntityType = "kb_category"

func payload(c kb.Category) map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "slug": c.Slug, "parent_id": c.ParentID, "audience": string(c.Audience),
		"sort_key": c.SortKey, "path": c.Path, "depth": c.Depth, "language": c.Language, "version": c.Version}
}

// pending is one event: the category, its effective audience before and after the change and the fields that changed. Every read happens
// before the first Emit (the unit audits at Emit, and the lock order of data-model 02 3.1 puts domain statements before it).
type pending struct {
	typ           string
	c             kb.Category
	before, after kb.Audience
	changed       []string
	from          map[string]any
	staff         bool           // staff-only envelope even when customers can read the category (a scope change: see bumpScoped)
	extra         map[string]any // more payload keys
	audit         string         // the step of an audit row (action = the event type, level log); empty writes none
}

// emitAll stages one event per change. events.Audience has no all-customers or tier form, only id lists, so the events carry
// Audience{Internal} (staff) and say in the payload whether customers could read the category before and after
// (customer_visible_before/after, effective_audience, may_be_scoped); the sync fan-out expands that to customers (OWNER item).
func emitAll(ctx context.Context, tx db.Tx, evs []pending) error {
	for _, p := range evs {
		if err := emitOne(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}

func emitOne(ctx context.Context, tx db.Tx, p pending) error {
	c := p.c
	v := c.Version
	ent := events.EntityRef{Type: EntityType, ID: c.ID, Key: c.Path, Version: &v}
	body := map[string]any{"v": 1, "category": payload(c), "effective_audience": string(p.after),
		"customer_visible_before": customerVisible(p.before), "customer_visible_after": customerVisible(p.after),
		"may_be_scoped": p.after == kb.AudienceCustomers || p.before == kb.AudienceCustomers}
	action := "update"
	switch p.typ {
	case evCreated:
		action = "create"
	case evDeleted:
		action, body["category"] = "remove", map[string]any{"id": c.ID}
		body["category_id"] = c.ID
	}
	if len(p.changed) > 0 {
		body["changed"] = p.changed
	}
	for k, v := range p.extra {
		body[k] = v
	}
	from := p.from
	if p.before != p.after {
		from = map[string]any{}
		for k, x := range p.from {
			from[k] = x
		}
		from["effective_audience"] = string(p.before)
	}
	vis := "internal"
	if !p.staff && (customerVisible(p.before) || customerVisible(p.after)) {
		vis = "customer"
	}
	ev := events.Event{
		Type: p.typ, Entity: ent, Payload: body, UpdatedFrom: from, Visibility: vis,
		Audience:       events.Audience{Internal: true},
		IdempotencyKey: events.IKVersion(c.ID, c.Version),
		Change:         &events.ChangeSpec{EntityType: EntityType, Action: action, Channels: []string{"ws"}},
	}
	if p.audit != "" {
		ev.Audit = &events.AuditRow{Action: p.typ, Outcome: "success", Level: "log", Target: ent, Details: map[string]any{"category": "data", "reason": p.audit}}
	}
	return events.From(tx).Emit(ctx, ev)
}
