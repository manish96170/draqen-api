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

// emit stages one catalogue event of the category in the transaction of tx (outbox, change_log and sync id come with the unit).
// changed names the columns an update touched; from carries their previous values (`updated_from`, F13 5.1); old is the audience before
// the change, so readers that lose access get the invalidation too.
func (s *Service) emit(ctx context.Context, tx db.Tx, typ string, c kb.Category, old kb.Audience, changed []string, from map[string]any) error {
	aud, vis, err := s.audienceOf(ctx, tx, c, old)
	if err != nil {
		return err
	}
	v := c.Version
	ent := events.EntityRef{Type: EntityType, ID: c.ID, Key: c.Path, Version: &v}
	p := map[string]any{"v": 1, "category": payload(c)}
	action := "update"
	switch typ {
	case evCreated:
		action = "create"
	case evDeleted:
		action, p["category"] = "remove", map[string]any{"id": c.ID}
		p["category_id"] = c.ID
	}
	if len(changed) > 0 {
		p["changed"] = changed
	}
	return events.From(tx).Emit(ctx, events.Event{
		Type: typ, Entity: ent, Payload: p, UpdatedFrom: from, Visibility: vis, Audience: aud,
		IdempotencyKey: events.IKVersion(c.ID, c.Version),
		Change:         &events.ChangeSpec{EntityType: EntityType, Action: action, Channels: []string{"ws"}},
	})
}
