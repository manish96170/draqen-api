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
	keep    bool // de-escalation (unpublish, archive, cancel schedule): allowed after the kb plan lapsed, so content can always be taken down
	noPath  bool // skips the language path lock (the writer changes no slug, category or path)
	guard   bool // takes the workspace guard lock first (the action can make the article published)
	need    func(ctx context.Context, actor reqctx.Actor, a Article) error
	allow   func(a Article) error
	run     func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, now time.Time) (Article, error)
}

// act runs one locked writer. On an error the returned Article is not meaningful and must be ignored by the caller (it may hold the locked row).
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
	a, err := s.lockSetPaths(ctx, tx, ws, ac.id, func(Peek) bool { return ac.guard }, !ac.noPath)
	if err != nil {
		return a, err
	}
	if a.DeletedAt != nil {
		return a, kb.NotFound("article")
	}
	// Order as in KB-06 (Update, Delete): deleted is 404, then the permission (403), then the plan (402), then the version (409), then the state.
	// A hidden but live article is not 404 for an actor who holds the atom: the writers need kb.publish/kb.author, which the same actor's reads
	// do not imply, so the 403 is the uniform answer for everyone who lacks the atom, as it is in KB-06.
	if err = ac.need(ctx, actor, a); err != nil {
		return a, err
	}
	if !ac.keep {
		if err = s.entitled(ctx, tx, ws, FeatureKB); err != nil {
			return a, err
		}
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
	out, err := ac.run(ctx, tx, ws, a, clock.From(ctx).Now())
	if err != nil {
		return out, err
	}
	return s.respond(ctx, tx, actor, out)
}

// respond projects the answer to what the actor may read, as conflict() does: the authoring view (draft, review comment, reviewer, author,
// schedule) only for an actor who may read drafts of this article; otherwise the article through the audience predicate, or a bare id when
// the actor may not read it at all.
func (s *Service) respond(ctx context.Context, tx db.Tx, actor reqctx.Actor, a Article) (Article, error) {
	w, err := s.viewerOf(ctx, tx, actor, "")
	if err != nil {
		return a, err
	}
	if ok, err := s.canDraft(ctx, actor, scopeOf(actor, a)); err != nil {
		return a, err
	} else if ok && w.v.CanSeeInternal() {
		return a, nil
	}
	out := Article{}
	out.ID, out.WorkspaceID = a.ID, a.WorkspaceID
	if seen, err := s.store.Get(ctx, tx, a.WorkspaceID, w.v, false, a.ID); err == nil {
		out = Project(w.v, seen)
	}
	// Only SetScopes sets scopesLoaded, and it requires kb.publish before any read, so every caller here holds kb.publish. A new writer that sets
	// scopesLoaded must do the same; CanSeeInternal alone is not the permission to read scope labels.
	if w.v.CanSeeInternal() { // the list the caller just wrote (kb.publish) is theirs to read, also of a draft they may not otherwise read
		out.Scopes, out.scopesLoaded = a.Scopes, a.scopesLoaded
	}
	return out, nil
}

// entitled is the plan check: a missing feature is 402 entitlement_required with the feature name (RULE-42).
func (s *Service) entitled(ctx context.Context, q db.Querier, ws uuid.UUID, feature string) error {
	ok, err := s.ents.Has(ctx, q, ws, feature)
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
