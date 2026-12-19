// kb:authoring

package article

import (
	"context"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Catalogue names (events.md 3.11).
const (
	evCreated     = "kb_article.created"
	evUpdated     = "kb_article.updated"
	evDeleted     = "kb_article.deleted"
	evUnpublished = "kb_article.unpublished"
)

// EntityType is the change_log and outbox entity type of an article.
const EntityType = "kb_article"

// pending is one event of a write. before and after say whether customers could read the article (published, audience and category chain)
// before and after the change; every read happens before the first Emit (the unit allocates the sync id there).
type pending struct {
	typ           string
	a             Article
	before, after bool
	changed       []string
}

// payload never carries the title or slug of an internal article (RULE-30): ids, state and version only.
func payload(a Article) map[string]any {
	p := map[string]any{"id": a.ID, "audience": string(a.Audience), "status": string(a.Status), "version": a.Version, "category_id": a.CategoryID,
		"language": a.Language, "translation_group_id": a.TranslationGroupID}
	if a.Audience != kb.AudienceInternal {
		p["slug"], p["title"], p["path"] = a.Slug, a.Title, a.Path
	}
	return p
}

// emitAll stages the events. events.Audience has no all-customers or tier form, only id lists, so the events carry Audience{Internal: true}
// (staff) and say in the payload whether customers could read the article before and after (customer_visible_before/after): no customer
// id is ever enumerated (the fan-out expands it). kb_article.created is internal by the catalogue.
func emitAll(ctx context.Context, tx db.Tx, evs []pending) error {
	for _, p := range evs {
		if err := emitOne(ctx, tx, p); err != nil {
			return err
		}
	}
	return nil
}

func emitOne(ctx context.Context, tx db.Tx, p pending) error {
	a := p.a
	v := a.Version
	ent := events.EntityRef{Type: EntityType, ID: a.ID, Key: a.Path, Version: &v}
	body := map[string]any{"v": 1, "article": payload(a), "customer_visible_before": p.before, "customer_visible_after": p.after}
	if len(p.changed) > 0 {
		body["changed"] = p.changed
	}
	vis, action := "internal", "update"
	if (p.before || p.after) && p.typ != evCreated {
		vis = "customer"
	}
	switch p.typ {
	case evCreated:
		action = "create"
	case evDeleted:
		action = "remove"
	}
	return events.From(tx).Emit(ctx, events.Event{
		Type: p.typ, Entity: ent, Payload: body, Visibility: vis,
		Audience:       events.Audience{Internal: true},
		IdempotencyKey: events.IKVersion(a.ID, a.Version),
		Change:         &events.ChangeSpec{EntityType: EntityType, Action: action, Channels: []string{"ws"}},
	})
}
