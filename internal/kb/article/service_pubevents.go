// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// publishEvents stages what a publish tells: kb_article.status_changed when the status moved, and kb_article.published (customers see it when
// the article becomes readable: the url and the title are in the envelope only then, P1-7).
func (s *Service) publishEvents(ctx context.Context, tx db.Tx, old, out Article, chain []ChainNode) error {
	was := customerVisible(old.Status == kb.StatusPublished, old.Audience, effective(chain))
	now := customerVisible(true, out.Audience, effective(chain))
	extra := map[string]any{"article_id": out.ID, "version_id": out.PublishedVersionID, "audience": string(out.Audience)}
	if now {
		url, err := s.urls.ArticleURL(ctx, out.WorkspaceID, out)
		if err != nil {
			return err
		}
		extra["url"] = url
	}
	var evs []pending
	if old.Status != kb.StatusPublished {
		evs = append(evs, pending{typ: evStatusChanged, a: out, internal: true, extra: map[string]any{"from": string(old.Status), "to": string(out.Status)}})
	}
	evs = append(evs, pending{typ: evPublished, a: out, before: was, after: now, oldPath: old.Path, extra: extra, audit: "publish"})
	return emitAll(ctx, tx, evs)
}

func scheduleEvent(out Article, at time.Time, by uuid.UUID) pending {
	return pending{typ: evScheduled, a: out, internal: true, audit: "schedule",
		extra: map[string]any{"article_id": out.ID, "publish_at": at, "scheduled_by_id": by}}
}
