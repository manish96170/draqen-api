// kb:authoring

package category

import (
	"context"
	"strconv"

	"github.com/google/uuid"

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

// pending is one event whose audience is already resolved. Every read happens before the first Emit (the unit audits at Emit, and the
// lock order of data-model 02 3.1 puts domain statements before it).
type pending struct {
	typ     string
	c       kb.Category
	aud     events.Audience
	vis     string
	changed []string
	from    map[string]any
	via     string
}

// plan resolves the audience of a change from before to after.
func (c *audCalc) plan(ctx context.Context, tx db.Tx, typ string, cat kb.Category, before, after audState, changed []string, from map[string]any) (pending, error) {
	aud, vis, err := c.audience(ctx, tx, before, after)
	return pending{typ: typ, c: cat, aud: aud, vis: vis, changed: changed, from: from}, err
}

// emitAll stages the events. A customer audience larger than MaxAudienceChunk is split over several events of the same transaction (the
// envelope has a size bound and events.Audience has no all-customers form), never truncated.
func emitAll(ctx context.Context, tx db.Tx, evs []pending) error {
	for _, p := range evs {
		ids := p.aud.Customers
		for i := 0; i == 0 || i*MaxAudienceChunk < len(ids); i++ {
			chunk := ids[min(i*MaxAudienceChunk, len(ids)):min((i+1)*MaxAudienceChunk, len(ids))]
			if err := emitOne(ctx, tx, p, chunk, i); err != nil {
				return err
			}
		}
	}
	return nil
}

func emitOne(ctx context.Context, tx db.Tx, p pending, chunk []uuid.UUID, i int) error {
	c := p.c
	v := c.Version
	ent := events.EntityRef{Type: EntityType, ID: c.ID, Key: c.Path, Version: &v}
	body := map[string]any{"v": 1, "category": payload(c)}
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
	ik := events.IKVersion(c.ID, c.Version) + p.via
	if i > 0 {
		ik += ":c" + strconv.Itoa(i)
	}
	return events.From(tx).Emit(ctx, events.Event{
		Type: p.typ, Entity: ent, Payload: body, UpdatedFrom: p.from, Visibility: p.vis,
		Audience:       events.Audience{Internal: true, Customers: chunk},
		IdempotencyKey: ik,
		Change:         &events.ChangeSpec{EntityType: EntityType, Action: action, Channels: []string{"ws"}},
	})
}
