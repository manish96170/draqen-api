package gates

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

const (
	atomOverride = "gate.override"
	atomBypass   = "import.bypass_gates"
)

// AuthzPolicy answers the atoms through authz.Authorizer.Can (only .Allow is read).
type AuthzPolicy struct {
	Authz  authz.Authorizer
	Grants BypassGrants
}

func (p AuthzPolicy) CanOverride(ctx context.Context, _ db.Querier, a reqctx.Actor, team uuid.UUID) (bool, error) {
	d, err := p.Authz.Can(ctx, a, atomOverride, authz.Scope{TeamID: team})
	return d.Allow, err
}

func (p AuthzPolicy) CanBypass(ctx context.Context, q db.Querier, a reqctx.Actor, team uuid.UUID) (uuid.UUID, bool, error) {
	d, err := p.Authz.Can(ctx, a, atomBypass, authz.Scope{TeamID: team})
	if err != nil || !d.Allow || p.Grants == nil {
		return uuid.Nil, false, err
	}
	return p.Grants.Active(ctx, q, team)
}
