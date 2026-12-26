// kb:authoring

package article

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// checkPublish runs everything that decides whether the locked article may go (or be scheduled to go) public, in the transaction that holds
// its lock set: the category must be live (422 kb.category_unavailable, not a gate), the plan must hold kb_public for a public article (402),
// then the gates of RULE-6 return every failure at once (422 gate_failed). It returns the category chain for the events.
func (s *Service) checkPublish(ctx context.Context, tx db.Tx, ws uuid.UUID, a Article) ([]ChainNode, error) {
	chain, err := s.chainOf(ctx, tx, a)
	if err != nil {
		return nil, err
	}
	for _, n := range chain {
		if n.Deleted || n.Hidden {
			return nil, CategoryUnavailable()
		}
	}
	if a.CategoryID != nil && len(chain) == 0 {
		return nil, CategoryUnavailable()
	}
	if a.Audience == "public" {
		if err = s.entitled(ctx, tx, ws, FeatureKBPublic); err != nil {
			return nil, err
		}
	}
	in := GateInput{Article: a, Draft: *a.Draft, Chain: chain}
	if in.RequireReview, err = s.settings.RequireReview(ctx, tx, ws); err != nil {
		return nil, err
	}
	taken, err := s.store.SlugsTaken(ctx, tx, ws, a.Language, a.CategoryID, a.ID, []string{strings.ToLower(a.Slug)})
	if err != nil {
		return nil, err
	}
	in.SlugTaken = taken[strings.ToLower(a.Slug)]
	if fails := EvaluateGates(in); len(fails) > 0 {
		return nil, GateError(fails)
	}
	return chain, nil
}

// chainOf is the category chain of the article, root first; nil without a category.
func (s *Service) chainOf(ctx context.Context, tx db.Tx, a Article) ([]ChainNode, error) {
	if a.CategoryID == nil {
		return nil, nil
	}
	return s.store.Chain(ctx, tx, a.WorkspaceID, *a.CategoryID)
}
