// kb:authoring

package article

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// SetScopes is setKbArticleScopes (RULE-3): the list replaces the stored scopes, by a diff, in the transaction of the one locked row of the
// article (the lock set of KB-06, no guard lock: scopes change neither the audience, the category nor the status). kb.publish at the
// workspace, for a draft too (the contract has one atom); the plan; the version; then the shape of the list (Normalize, 422) and the audience: a non-empty list needs audience customers
// (422 kb.scopes_need_customers_audience), an empty one is always allowed (it clears; with no rows it writes nothing). The ids are checked
// by one generic 422 naming only the index in the list as sent. A change bumps the version and emits kb_article.updated changed
// [audience_scopes] with counts; an unchanged list writes and emits nothing. Scopes only narrow what customers read (the predicate ANDs the
// article scopes with those of the category chain), so no RULE-4 check and no site bump apply: only audience customers is ever scoped.
// RULE-3 chain rule (article AND category scopes) is enforced at read only (visibility predicate); a write checks nothing of the category,
// so an article list wider than its category's opens nothing. The language path lock is skipped (no slug or category changes).
func (s *Service) SetScopes(ctx context.Context, actor reqctx.Actor, in ScopesInput) (Article, error) {
	if err := validVersion(in.ExpectedVersion); err != nil {
		return Article{}, err
	}
	var want []scopes.Ref
	return s.act(ctx, actor, action{id: in.ID, version: in.ExpectedVersion, need: s.needPublish, noPath: true,
		allow: func(a Article) error {
			var perr *apperr.Error
			if want, perr = scopes.Normalize(in.Scopes); perr != nil { // after 404, 403, 402 and 409: an unauthorised caller learns nothing from the shape
				return perr
			}
			if len(want) > 0 && a.Audience != kb.AudienceCustomers {
				return kb.ScopesNeedCustomers()
			}
			return nil
		},
		run: func(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article, _ time.Time) (Article, error) {
			return s.applyScopes(ctx, tx, a, in.Scopes, want)
		}})
}

// applyScopes runs on the locked row. sent is the list as the caller sent it (the index of a bad entry is its index there), want the
// normalised one that is stored.
func (s *Service) applyScopes(ctx context.Context, tx db.Tx, a Article, sent, want []scopes.Ref) (Article, error) {
	ws := a.WorkspaceID
	// ValidateRefs reads customers and tiers without a lock: a customer deleted or merged right after the check leaves a dangling row, which
	// fails closed (the predicate matches no viewer) and is repaired by the merge consumer (PR3) or an edit of the list.
	have, err := scopes.List(ctx, tx, ws, kb.TargetArticle, a.ID)
	if err != nil {
		return a, err
	}
	if e := scopes.ValidateRefs(ctx, tx, ws, sent, have); e != nil {
		return a, e
	}
	var added, removed int
	if len(want) > 0 || a.Audience == kb.AudienceCustomers { // an empty list on another audience is a no-op: stored rows are kept
		if added, removed, err = scopes.Apply(ctx, tx, ws, kb.TargetArticle, a.ID, want, s.newID); err != nil {
			return a, scopeWriteError(err)
		}
	}
	out := a
	if added+removed > 0 {
		if out, err = s.bumpScoped(ctx, tx, a, added, removed); err != nil {
			return a, err
		}
	}
	cur, err := scopes.List(ctx, tx, ws, kb.TargetArticle, a.ID)
	if err != nil {
		return a, err
	}
	out.Scopes, out.scopesLoaded = []ScopeView{}, true
	labels, err := s.store.ScopeLabels(ctx, tx, ws, cur)
	if err != nil {
		return a, err
	}
	for _, c := range cur {
		out.Scopes = append(out.Scopes, ScopeView{ScopeType: c.ScopeType, ScopeID: c.ScopeID, Label: labels[c.ScopeID]})
	}
	return out, nil
}

// bumpScoped raises the version and stages the event (the counts are in its payload; no customer or tier id leaves the table) and the audit row (the audit metadata schema takes ids and enums only, so reason scopes).
func (s *Service) bumpScoped(ctx context.Context, tx db.Tx, a Article, added, removed int) (Article, error) {
	if _, err := s.store.BumpVersion(ctx, tx, a.WorkspaceID, a.ID); err != nil {
		return a, err
	}
	chain, err := s.chainOf(ctx, tx, a)
	if err != nil {
		return a, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, a.WorkspaceID, a.ID)
	if err != nil {
		return a, err
	}
	seen := customerVisible(out.Status == kb.StatusPublished, out.Audience, effective(chain))
	counts := map[string]any{"added": added, "removed": removed}
	// The event model has one customer_visible_before/after flag per envelope, not one per customer: a per-customer gain or loss cannot be
	// said. The envelope is therefore staff only (internal: visibility internal, never a customer envelope), so a customer who loses access
	// gets no title or path; the counts say what changed, and readers catch up with the 60 s cache of the predicate.
	ev := pending{typ: evUpdated, a: out, before: seen, after: seen, internal: true, changed: []string{"audience_scopes"}, oldPath: out.Path,
		extra: map[string]any{"scopes_changed": counts}, audit: "scopes"}
	return out, emitAll(ctx, tx, []pending{ev})
}

// scopeWriteError turns a unique violation of the scope rows (a writer outside the article lock) into a retry of the whole transaction.
func scopeWriteError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.TableName == "kb_audience_scopes" {
		return errRetry
	}
	return err
}
