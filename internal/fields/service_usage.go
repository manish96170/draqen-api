package fields

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// ExactCount is the count above which issues_with_value is an estimate (RULE-49).
const (
	ExactCount = 100000
	maxRefs    = 500
	maxLayers  = 500
)

// Usage is getFieldUsage: the issues that hold a value (exact up to 100,000, then estimated) and the references and layers that name the
// field. Lists are capped; references_truncated says so. Needs field.usage.read.
func (s *Service) Usage(ctx context.Context, q db.Querier, actor reqctx.Actor, id uuid.UUID) (Usage, error) {
	ws, err := wsOf(ctx, actor)
	if err != nil {
		return Usage{}, err
	}
	d, gerr := s.d.Store.Get(ctx, q, ws, id, false)
	var u Usage
	if gerr == nil {
		if u, err = s.collect(ctx, q, ws, d); err != nil {
			return Usage{}, err
		}
	}
	if err = s.d.Authz.Require(ctx, actor, AtomUsage, authz.Scope{}, true); err != nil {
		return Usage{}, err
	}
	return u, orNotFound(gerr)
}

func (s *Service) collect(ctx context.Context, q db.Querier, ws uuid.UUID, d Def) (Usage, error) {
	n, err := s.d.Store.CountValues(ctx, q, ws, d, ExactCount+1)
	if err != nil {
		return Usage{}, err
	}
	refs, err := s.d.Store.References(ctx, q, ws, *d.ID, maxRefs+1)
	if err != nil {
		return Usage{}, err
	}
	layers, err := s.d.Store.Layers(ctx, q, ws, *d.ID, maxLayers)
	if err != nil {
		return Usage{}, err
	}
	u := Usage{IssuesWithValue: Count{Count: min(n, ExactCount), Estimated: n > ExactCount}, References: refs, Layers: layers}
	if len(refs) > maxRefs {
		u.References, u.ReferencesTruncated = refs[:maxRefs], true
	}
	if u.References == nil {
		u.References = []Reference{}
	}
	if u.Layers == nil {
		u.Layers = []Layer{}
	}
	return u, nil
}
