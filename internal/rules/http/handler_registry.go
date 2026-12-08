package ruleshttp

import (
	"context"
	"net/http"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/rules/registry"
)

const atomRead = "rule.read"

var (
	snapOnce sync.Once
	snap     registry.Snapshot
)

// RuleRegistry is GET /v1/rules/registry (ruleRegistry): the static registries of the launch release, identical for every
// workspace. The caller needs rule.read at workspace level; the entitlement gate is the router's. The snapshot is built once and
// only read afterwards.
func RuleRegistry(gate authz.Authorizer) router.Handler {
	return func(ctx context.Context, r *router.Request) (*router.Response, error) {
		if err := gate.Require(ctx, r.Actor, atomRead, authz.Scope{}, false); err != nil {
			return nil, err
		}
		snapOnce.Do(func() { snap = registry.Default().Snapshot() })
		return &router.Response{Status: http.StatusOK, Body: snap}, nil
	}
}
