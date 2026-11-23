package visibility

import (
	"context"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/sqlb"
)

type l1c struct{ reg *Registry }

// NewL1cOrg is the organisation separation layer of 01 4.4 for the entities with an organisation column. A member with an organisation
// sees its own rows and the shared (NULL) ones; a member without one sees every organisation. The mode is not read: in single company
// mode no row has an organisation, so the predicate keeps everything, and it can never admit more than the cross-company one.
func NewL1cOrg(reg *Registry) LayerProvider { return l1c{orDefault(reg)} }

func (l1c) Layer() Layer { return L1cOrg }

func (l l1c) Entities() []Entity {
	var out []Entity
	for _, e := range l.reg.Entities() {
		if s, _ := l.reg.Get(e); s.OrgCol != "" {
			out = append(out, e)
		}
	}
	return out
}

func (l l1c) Fragment(ctx context.Context, _ db.Querier, req Request, snap *authz.ActorSnapshot) (sqlb.Fragment, Meta, error) {
	sh, err := sharedFrom(ctx)
	if err != nil {
		return nil, Meta{}, err
	}
	if snap.OrganizationID == uuid.Nil {
		return nil, Meta{Trivial: true}, nil
	}
	col, org := req.Alias+"."+sh.spec.OrgCol, snap.OrganizationID.String()
	return frag(func(b *sqlb.Builder) string { return col + " IS NULL OR " + col + " = " + b.Arg(org) + "::uuid" }), Meta{}, nil
}
