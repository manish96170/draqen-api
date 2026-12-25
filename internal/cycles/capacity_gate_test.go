package cycles_test

import (
	"context"

	"github.com/manish96170/draqen-api/internal/platform/apperr"
	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/testkit"
)

type capSetting struct {
	off bool
	err error
}

type ownGate struct {
	*testkit.Authorizer
	ownOnly bool
	asked   []string
	scopes  []authz.Scope
}

func (g *ownGate) Require(ctx context.Context, a reqctx.Actor, atom string, sc authz.Scope, hide bool) error {
	g.asked = append(g.asked, atom)
	g.scopes = append(g.scopes, sc)
	if atom == "cycle.capacity.edit" && g.ownOnly && sc.Attrs.CreatorID != a.UserID {
		return apperr.New(apperr.CodeForbidden, "")
	}
	return g.Authorizer.Require(ctx, a, atom, sc, hide)
}
