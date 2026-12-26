// kb:authoring

package article

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// FeatureKB and FeatureKBPublic are the plan features of RULE-42.
const (
	FeatureKB       = "kb"
	FeatureKBPublic = "kb_public"
)

// action is one locked writer of the review and publish family. One row lock decides it: the lock set of KB-06 (guard when the action can
// make an article published, language lock, category chain share lock root to leaf, then the article row), then permission, expected version,
// state and the effect, all on the locked row. Nothing is read from the row before the lock.
type action struct {
	id      uuid.UUID
	version int  // expected_version; 0 for the idempotent cancel of a schedule
	guard   bool // takes the workspace guard lock first (the action can make the article published)
	need    func(ctx context.Context, actor reqctx.Actor, a Article) error
	allow   func(a Article) error
	run     func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time) (Article, error)
}

func (s *Service) act(ctx context.Context, actor reqctx.Actor, ac action) (out Article, err error) {
	if err = ctx.Err(); err != nil {
		return out, err
	}
	err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) error {
		var e error
		out, e = s.actLocked(ctx, tx, actor, ws, ac)
		return e
	})
	return out, err
}

func (s *Service) actLocked(ctx context.Context, tx db.Tx, actor reqctx.Actor, ws uuid.UUID, ac action) (Article, error) {
	a, err := s.lockSet(ctx, tx, ws, ac.id, func(Peek) bool { return ac.guard })
	if err != nil {
		return a, err
	}
	if a.DeletedAt != nil {
		return a, kb.NotFound("article")
	}
	if err = ac.need(ctx, actor, a); err != nil {
		return a, err
	}
	if err = s.entitled(ctx, ws, FeatureKB); err != nil {
		return a, err
	}
	if ac.version != 0 && ac.version != a.Version {
		return a, s.conflict(ctx, tx, actor, a)
	}
	if err = ac.allow(a); err != nil {
		return a, err
	}
	if err = ctx.Err(); err != nil {
		return a, err
	}
	return ac.run(ctx, tx, ws, a, clock.From(ctx).Now())
}

// entitled is the plan check: a missing feature is 402 entitlement_required with the feature name (RULE-42).
func (s *Service) entitled(ctx context.Context, ws uuid.UUID, feature string) error {
	ok, err := s.ents.Has(ctx, ws, feature)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.EntitlementRequired(feature)
	}
	return nil
}

func validVersion(v int) error {
	if v <= 0 {
		return fieldErr("expected_version", "required", "Required and positive.")
	}
	return nil
}
