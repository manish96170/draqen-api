// kb:authoring

package article

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

func (s *Service) needPublish(ctx context.Context, actor reqctx.Actor, _ Article) error {
	return s.authz.Require(ctx, actor, AtomPublish, authz.Scope{}, false)
}

// Publish is publishKbArticle (RULE-6, RULE-7): the working draft goes public now, or at in.PublishAt. kb.publish; the gates and the plan
// are checked on the locked row, in the transaction that writes. A published article without a newer draft, and an archived one, have nothing
// to publish (422); a second publish with the same expected_version is the 409 of the version. A publish now takes the workspace guard lock
// first (the status becomes published: trigger ck_kb_articles_published_audience).
func (s *Service) Publish(ctx context.Context, actor reqctx.Actor, in PublishInput) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	if utf8.RuneCountInString(in.ChangeNote) > MaxChangeNoteLen {
		return Article{}, fieldErr("change_note", "too_long", "At most 500 characters.")
	}
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion, guard: in.PublishAt == nil, need: s.needPublish,
		allow: func(a Article) error {
			if a.Status == kb.StatusArchived || a.Draft == nil {
				return NothingToPublish()
			}
			return nil
		},
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time) (Article, error) {
			if in.PublishAt != nil {
				return s.schedule(ctx, tx, actor, ws, a, *in.PublishAt, now)
			}
			return s.publishNow(ctx, tx, ws, a, now, in.ChangeNote)
		}})
}

func (s *Service) publishNow(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time, note string) (Article, error) {
	chain, err := s.checkPublish(ctx, tx, ws, a)
	if err != nil {
		return a, err
	}
	var n *string
	if note = strings.TrimSpace(note); note != "" {
		n = &note
	}
	out, err := s.writePublish(ctx, tx, ws, a, now, n)
	if err != nil {
		return a, err
	}
	return out, s.publishEvents(ctx, tx, a, out, chain)
}
