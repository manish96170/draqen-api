package settings

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/entitlements"
)

var (
	ErrNoTxContext      = errors.New("settings: no transaction context (run inside db.WithTx or db.Read)")
	ErrForeignWorkspace = errors.New("settings: workspace differs from the transaction's workspace")
	ErrUnknownKey       = errors.New("settings: key is not in the registry")
	ErrNotConfigured    = errors.New("settings: engine misconfigured")
)

// AncestorsFunc supplies the ancestors of a team, root first, direct parent last (team_closure, 01 3.13). Optional: without it a team has no
// ancestors, so sub-team inheritance does nothing (owner question: the table does not exist yet).
type AncestorsFunc func(ctx context.Context, q db.Querier, ws, team uuid.UUID) ([]uuid.UUID, error)

// Deps: Registry and Clock are required; Entitlements is required when any key has a feature_key (a write to such a key is refused without it).
type Deps struct {
	Registry     Registry
	Entitlements entitlements.Service
	Epoch        EpochFunc // with Bump; both nil: process-local epochs
	Bump         BumpFunc
	Teams        AncestorsFunc
	Clock        clock.Clock
	TTL          time.Duration
}

// Engine implements Service.
type Engine struct {
	reg     Registry
	ent     entitlements.Service
	epoch   EpochFunc
	bump    BumpFunc
	teams   AncestorsFunc
	clk     clock.Clock
	ttl     time.Duration
	cache   *cache
	schemas map[Key]*jsonschema.Schema
	scopeOK func(string) bool
}

var _ Service = (*Engine)(nil)

func New(d Deps) (*Engine, error) {
	if d.Registry == nil || d.Clock == nil {
		return nil, fmt.Errorf("%w: registry and clock are required", ErrNotConfigured)
	}
	ttl := d.TTL
	if ttl == 0 {
		ttl = DefaultTTL
	}
	if ttl < 0 || ttl > MaxTTL {
		return nil, fmt.Errorf("%w: TTL %s is outside (0, %s]", ErrNotConfigured, ttl, MaxTTL)
	}
	if d.Epoch == nil && d.Bump == nil {
		l := NewLocalEpochs()
		d.Epoch, d.Bump = l.Epoch, l.Bump
	}
	if d.Epoch == nil || d.Bump == nil {
		return nil, fmt.Errorf("%w: Epoch and Bump come as a pair", ErrNotConfigured)
	}
	e := &Engine{reg: d.Registry, ent: d.Entitlements, epoch: d.Epoch, bump: d.Bump, teams: d.Teams, clk: d.Clock, ttl: ttl, cache: newCache(),
		schemas: map[Key]*jsonschema.Schema{}, scopeOK: scopeSupported}
	for _, def := range d.Registry.All() {
		sch, err := compileSchema(def.Schema)
		if err != nil {
			return nil, fmt.Errorf("%w: %q: %s", ErrInvalidDef, def.Key, firstLine(err))
		}
		e.schemas[def.Key] = sch
	}
	return e, nil
}

func (e *Engine) Registry() Registry { return e.reg }

// Invalidate drops the cached map of ws (uuid.Nil: all); the events-config consumer calls it for InvalidationEvents.
func (e *Engine) Invalidate(ws uuid.UUID) { e.cache.invalidate(ws) }

func InvalidationEvents() []string {
	return []string{"setting.updated", "setting.locked", "setting.unlocked"}
}

func txInfo(ctx context.Context, ws uuid.UUID) (db.TxInfo, error) {
	ti, ok := db.TxInfoFrom(ctx)
	switch {
	case !ok:
		return ti, ErrNoTxContext
	case ws == uuid.Nil || ti.Workspace != ws:
		return ti, ErrForeignWorkspace
	}
	return ti, nil
}

func (e *Engine) Resolve(ctx context.Context, q db.Querier, ws uuid.UUID, key Key, c Context) (Resolved, error) {
	ti, err := txInfo(ctx, ws)
	if err != nil {
		return Resolved{}, err
	}
	def, ok := e.reg.Def(key)
	if !ok {
		return Resolved{}, fmt.Errorf("%w: %q", ErrUnknownKey, key)
	}
	m, err := e.loadMap(ctx, q, ws, ti)
	if err != nil {
		return Resolved{}, err
	}
	return e.resolveIn(ctx, q, ws, def, m, c, ti.Cacheable())
}
