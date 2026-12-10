package authzcache

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/db"
)

// Cache kinds and operations reported to Metrics.
const (
	KindWorkspace = "workspace"
	KindActor     = "actor"

	OpHit       = "hit"
	OpMiss      = "miss"
	OpShared    = "shared" // joined a load that was already running
	OpEvict     = "evict"  // dropped by the size bound
	OpRaced     = "raced"  // an epoch bump raced the build; it ran again
	OpLoad      = "load"   // a build finished (Elapsed set)
	OpLoadError = "load_error"
	OpBypass    = "bypass" // not cacheable (writing or unnamed transaction), loaded fresh
)

// InheritSettingKey is the team setting that InheritFunc resolves into TeamNode.InheritAccess (01 4.2 step 7).
const InheritSettingKey = "team.inherit.access"

// InheritFunc reports the effective team setting InheritSettingKey of one team, read through q (the settings service of F00 backs it; the
// adapter is wiring, not part of this package so that it does not depend on the settings engine).
type InheritFunc func(ctx context.Context, q db.Querier, ws, team uuid.UUID) (bool, error)

// Event is one metrics observation.
type Event struct {
	Kind, Op string
	Elapsed  time.Duration
}

// Metrics receives events; it must not block.
type Metrics interface{ Observe(Event) }

// Config of New. Zero values take the defaults.
type Config struct {
	Clock clock.Clock
	// Inherit resolves team.inherit.access per team; nil means no team inherits access (fail closed).
	Inherit       InheritFunc
	Metrics       Metrics
	MaxWorkspaces int           // default 200 (F02 8.2)
	MaxActors     int           // default 50000
	TTL           time.Duration // default and ceiling authz.MaxTTL
}

const (
	defaultWorkspaces = 200
	defaultActors     = 50000
)

func (c Config) ttl() time.Duration {
	if c.TTL <= 0 || c.TTL > authz.MaxTTL {
		return authz.MaxTTL
	}
	return c.TTL
}
