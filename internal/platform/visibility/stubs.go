package visibility

import "github.com/manish96170/draqen-api/internal/platform/authz"

// NewComposer composes layers in the fixed order; canonical providers L1Teams, L1cOrg, L2MemberType, L3Permission ship in F00.
func NewComposer(a authz.Authorizer, providers ...LayerProvider) Composer {
	panic("visibility: not implemented (F00-U11)")
}
