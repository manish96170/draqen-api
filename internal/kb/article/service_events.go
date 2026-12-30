// kb:authoring

package article

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/events"
)

// Catalogue names (events.md 3.11).
const (
	evCreated     = "kb_article.created"
	evUpdated     = "kb_article.updated"
	evDeleted     = "kb_article.deleted"
	evUnpublished = "kb_article.unpublished"

	evStatusChanged = "kb_article.status_changed"
	evPublished     = "kb_article.published"
	evScheduled     = "kb_article.publish_scheduled"

	evVersionRestored = "kb_article.version_restored"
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
	oldPath       string // the path the article had before the change; named in the envelope only when customers could read it then
	internal      bool   // the catalogue type is staff-only (status_changed, publish_scheduled): never a customer envelope
	extra         map[string]any
	audit         string // the step of an audit row (action = the event type, level log); empty writes none
	outcome       string // the outcome of the audit row; empty is success
}

// payload never carries what identifies an article by its content (RULE-30, P1-7): ids, state and version only; the title, slug and path
// are added only when customers can read the article AFTER the change (never the new path of a newly hidden article); previous_path names the
// path that stops being readable, only when customers could read the article BEFORE. The category is an id.
func payload(a Article, readable bool, before bool, oldPath string) map[string]any {
	p := map[string]any{"id": a.ID, "audience": string(a.Audience), "status": string(a.Status), "version": a.Version, "category_id": a.CategoryID,
		"language": a.Language, "translation_group_id": a.TranslationGroupID}
	if readable {
		p["slug"], p["title"], p["path"] = a.Slug, a.Title, a.Path
	}
	if before && oldPath != "" && oldPath != a.Path {
		p["previous_path"] = oldPath
	}
	return p
}

// entityKey is the entity.key of an envelope: the path of an article customers can read, the article id for an internal one (a path derives
// from the title and the category names, which may be secret).
func entityKey(a Article, readable bool) string {
	if !readable {
		return a.ID.String()
	}
	return a.Path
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
	readable := p.after
	v := a.Version
	ent := events.EntityRef{Type: EntityType, ID: a.ID, Key: entityKey(a, readable), Version: &v}
	body := map[string]any{"v": 1, "article": payload(a, readable, p.before, p.oldPath), "customer_visible_before": p.before, "customer_visible_after": p.after}
	if len(p.changed) > 0 {
		body["changed"] = p.changed
	}
	for k, v := range p.extra {
		body[k] = v
	}
	vis, action := "internal", "update"
	if (p.before || p.after) && p.typ != evCreated && !p.internal {
		vis = "customer"
	}
	switch p.typ {
	case evCreated:
		action = "create"
	case evDeleted:
		action = "remove"
	}
	ev := events.Event{
		Type: p.typ, Entity: ent, Payload: body, Visibility: vis,
		Audience:       events.Audience{Internal: true},
		IdempotencyKey: events.IKVersion(a.ID, a.Version),
		Change:         &events.ChangeSpec{EntityType: EntityType, Action: action, Channels: []string{"ws"}},
	}
	if p.audit != "" {
		outcome := p.outcome
		if outcome == "" {
			outcome = "success"
		}
		ev.Audit = &events.AuditRow{Action: p.typ, Outcome: outcome, Level: "log", Target: ent, Details: map[string]any{"category": "data", "reason": p.audit}}
	}
	return events.From(tx).Emit(ctx, ev)
}
