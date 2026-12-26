package visibility

import (
	"errors"
	"reflect"
	"sync/atomic"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Every refusal is an error, never a wider predicate: the handler answers like an unknown resource (hidden equals absent).
var (
	ErrInvalidRequest  = errors.New("visibility: invalid request")
	ErrNoTx            = errors.New("visibility: no tenant transaction in context")
	ErrQuerierMismatch = errors.New("visibility: the querier is not the transaction of the context")
	ErrSystemActor     = errors.New("visibility: system actors do not compose visibility")
	ErrLayerMissing    = errors.New("visibility: required layer has no provider")
	ErrNoTeamLayer     = errors.New("visibility: a non-owner actor needs the L1 team layer")
	ErrLayerBroken     = errors.New("visibility: layer returned no fragment and did not declare itself trivial")
	ErrNoTemp          = errors.New("visibility: large predicate needs a db.Tx for its temp-table join")
	ErrNoShared        = errors.New("visibility: canonical provider called outside Compose")
	ErrNoSnapshots     = errors.New("visibility: no snapshot loader")
	ErrBadDeps         = errors.New("visibility: nil or unknown dependency")
)

// Options is additive (F00-U11): NewComposer takes only providers, so the snapshot loader comes from the L1 provider unless set here.
type Options struct {
	Snapshots authz.SnapshotLoader
	Clock     clock.Clock
	Registry  *Registry
}

var layerOrder = []Layer{L1Teams, L1bSecurity, L1cOrg, L2MemberType, L3Permission}

var tempSeq atomic.Uint64

type composer struct {
	a      authz.Authorizer
	reg    *Registry
	clk    clock.Clock
	loader authz.SnapshotLoader
	by     map[Layer][]LayerProvider
	memo   memo
	bad    error
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Interface, reflect.Chan:
		return r.IsNil()
	}
	return false
}

// NewComposer composes layers in the fixed order of F00 2.2. A nil authorizer or provider, a provider for an unknown layer, or a missing
// snapshot loader does not panic: every Compose then returns the error (fail closed).
func NewComposer(a authz.Authorizer, providers ...LayerProvider) Composer {
	return NewComposerWith(a, Options{}, providers...)
}

func NewComposerWith(a authz.Authorizer, o Options, providers ...LayerProvider) Composer {
	c := &composer{a: a, reg: o.Registry, clk: o.Clock, loader: o.Snapshots, by: map[Layer][]LayerProvider{}}
	if c.reg == nil {
		c.reg = DefaultRegistry()
	}
	if c.clk == nil {
		c.clk = clock.System()
	}
	if isNil(a) {
		c.bad = ErrBadDeps
	}
	for _, p := range providers {
		if isNil(p) || !slicesHas(layerOrder, p.Layer()) {
			c.bad = ErrBadDeps
			continue
		}
		c.by[p.Layer()] = append(c.by[p.Layer()], p)
		if s, ok := p.(interface{ SnapshotLoader() authz.SnapshotLoader }); ok && isNil(c.loader) {
			c.loader = s.SnapshotLoader()
		}
	}
	if isNil(c.loader) && c.bad == nil {
		c.bad = ErrNoSnapshots
	}
	return c
}

func slicesHas(ls []Layer, l Layer) bool {
	for _, x := range ls {
		if x == l {
			return true
		}
	}
	return false
}

func (c *composer) providers(l Layer, e Entity) []LayerProvider {
	var out []LayerProvider
	for _, p := range c.by[l] {
		for _, x := range p.Entities() {
			if x == e {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

func required(l Layer, s Spec) bool {
	switch l {
	case L1Teams:
		return hasCol(s, authz.ColTeam)
	case L1bSecurity:
		return s.Security
	case L1cOrg:
		return s.OrgCol != ""
	}
	return true
}
