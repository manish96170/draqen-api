// kb:authoring

package category

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/manish96170/draqen-api/internal/kb"
	"github.com/manish96170/draqen-api/internal/kb/scopes"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ErrScopesBusy is returned when a scope write lost the race for the same scope row too often. The handler must map it (like article.ErrBusy) to
// 409/503 with a retry hint, not to a 500.
var ErrScopesBusy = errors.New("category: scope write retried too often")

var errScopesRetry = errors.New("category: concurrent scope write, retry")

const scopeAttempts = 3

// SetScopes is setKbCategoryScopes (RULE-3): the list replaces the stored scopes of the category by a diff, in one transaction. Permission
// kb.category.manage (403, as every category writer), then the category (404), the version (409; 0 skips it, a negative one is 422), then the shape
// of the list (Normalize, 422) and the audience: a non-empty list needs audience customers (422 kb.scopes_need_customers_audience), an empty one
// is always allowed (it clears; on another audience it is a no-op and keeps the stored rows). The ids are checked by one generic 422 naming only the
// index in the list as sent. A change bumps the version and emits kb_category.updated changed [audience_scopes] with counts; an unchanged list
// writes and emits nothing.
//
// Locks: the category row FOR UPDATE and nothing before it. That is a subsequence of the KB-05 order (guard, language, chain, row): a scope change
// moves no path and changes no audience, parent or deletion, so it needs neither the guard lock (the RULE-4 triggers fire on UPDATE OF audience,
// parent_id, archived_at, deleted_at, never on version or on kb_audience_scopes) nor the language lock nor the chain, and it holds no lock that a
// move, an audience change or a delete waits for while it waits for theirs. The scope rows come last; the customer.merged rewrite locks scope
// rows only. RULE-3 chain rule (article AND category scopes) is enforced at read only.
func (s *Service) SetScopes(ctx context.Context, actor reqctx.Actor, in ScopesInput) (out Scoped, err error) {
	for try := 0; try < scopeAttempts; try++ {
		err = s.write(ctx, actor, func(ctx context.Context, tx db.Tx, ws uuid.UUID) (err error) {
			out, err = s.setScopes(ctx, tx, ws, in)
			return err
		})
		if !errors.Is(err, errScopesRetry) {
			return out, err
		}
	}
	return Scoped{}, ErrScopesBusy
}

func (s *Service) setScopes(ctx context.Context, tx db.Tx, ws uuid.UUID, in ScopesInput) (Scoped, error) {
	c, err := s.store.GetForUpdate(ctx, tx, ws, in.ID)
	if err != nil {
		return Scoped{}, err
	}
	if err = checkVersion(c, in.ExpectedVersion); err != nil {
		return Scoped{}, err
	}
	want, perr := scopes.Normalize(in.Scopes)
	if perr != nil {
		return Scoped{}, perr
	}
	if len(want) > 0 && c.Audience != kb.AudienceCustomers {
		return Scoped{}, kb.ScopesNeedCustomers()
	}
	have, err := scopes.List(ctx, tx, ws, kb.TargetCategory, c.ID)
	if err != nil {
		return Scoped{}, err
	}
	if e := scopes.ValidateRefs(ctx, tx, ws, in.Scopes, have); e != nil {
		return Scoped{}, e
	}
	var added, removed int
	if len(want) > 0 || c.Audience == kb.AudienceCustomers {
		if added, removed, err = scopes.Apply(ctx, tx, ws, kb.TargetCategory, c.ID, want, s.newID); err != nil {
			return Scoped{}, scopeWriteError(err)
		}
	}
	if added+removed > 0 {
		if c, err = s.bumpScoped(ctx, tx, c, added, removed); err != nil {
			return Scoped{}, err
		}
	}
	return s.scoped(ctx, tx, c)
}

// bumpScoped raises the version and stages the event. The event model has one customer_visible flag per envelope, not one per customer: a
// per-customer gain or loss cannot be said, so the envelope is staff only (visibility internal, never a customer envelope) and carries the counts;
// no customer or tier id leaves the table. Readers catch up with the 60 s cache of the predicate.
func (s *Service) bumpScoped(ctx context.Context, tx db.Tx, c kb.Category, added, removed int) (kb.Category, error) {
	if _, err := s.store.BumpVersion(ctx, tx, c.WorkspaceID, c.ID); err != nil {
		return c, err
	}
	chain, err := s.store.Ancestors(ctx, tx, c.WorkspaceID, c.ID)
	if err != nil {
		return c, err
	}
	out, err := s.store.GetForUpdate(ctx, tx, c.WorkspaceID, c.ID)
	if err != nil {
		return c, err
	}
	eff := effective(chain)
	ev := pending{typ: evUpdated, c: out, before: eff, after: eff, changed: []string{"audience_scopes"}, staff: true, audit: "scopes",
		extra: map[string]any{"scopes_changed": map[string]any{"added": added, "removed": removed}}}
	return out, emitAll(ctx, tx, []pending{ev})
}

// scoped reads the labels: the caller holds kb.category.manage (checked in write), the permission that edits the list, so names of customers and
// tiers of the workspace are visible to them; a deleted or merged customer shows no name.
func (s *Service) scoped(ctx context.Context, tx db.Tx, c kb.Category) (Scoped, error) {
	cur, err := scopes.List(ctx, tx, c.WorkspaceID, kb.TargetCategory, c.ID)
	if err != nil {
		return Scoped{}, err
	}
	labels, err := scopes.Labels(ctx, tx, c.WorkspaceID, cur)
	if err != nil {
		return Scoped{}, err
	}
	out := Scoped{Category: c, Scopes: []ScopeView{}}
	for _, r := range cur {
		out.Scopes = append(out.Scopes, ScopeView{ScopeType: r.ScopeType, ScopeID: r.ScopeID, Label: labels[scopes.Ref{Type: r.ScopeType, ID: r.ScopeID}]})
	}
	return out, nil
}

// scopeWriteError turns a unique violation of the scope rows (the merge rewrite stored the same row) into a retry of the whole transaction.
func scopeWriteError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.TableName == "kb_audience_scopes" {
		return errScopesRetry
	}
	return err
}
