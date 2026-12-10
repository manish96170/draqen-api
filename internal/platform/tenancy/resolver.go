package tenancy

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Options tunes a PlacementResolver; zero fields take the defaults of multi-company-deployment.md 4.2 and 10.2.
type Options struct {
	TTL          time.Duration // 30 s, spread by Jitter
	JitterPct    float64       // 0.2: each entry lives TTL * (1 +- JitterPct) so a fleet does not expire together
	NegativeTTL  time.Duration // DefaultNegativeTTL
	LimitsTTL    time.Duration // 15 s
	StaleIfError time.Duration // DefaultStaleIfError
	FetchTimeout time.Duration // 3 s per control-plane read
	MaxEntries   int           // 10000
	Clock        clock.Clock
	Jitter       func() float64 // uniform [0,1); tests inject a constant
}

func (o Options) withDefaults() Options {
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&o.TTL, 30*time.Second)
	def(&o.NegativeTTL, DefaultNegativeTTL)
	def(&o.LimitsTTL, 15*time.Second)
	def(&o.StaleIfError, DefaultStaleIfError)
	def(&o.FetchTimeout, 3*time.Second)
	if o.JitterPct <= 0 || o.JitterPct >= 1 {
		o.JitterPct = 0.2
	}
	if o.MaxEntries <= 0 {
		o.MaxEntries = 10000
	}
	if o.Clock == nil {
		o.Clock = clock.System()
	}
	if o.Jitter == nil {
		o.Jitter = clock.Jitter
	}
	return o
}

// PlacementResolver is the cached Resolver over a ControlStore. Safe for concurrent use. The database fence, not this cache, is authoritative.
type PlacementResolver struct {
	store ControlStore
	o     Options
	c     *cache
	sf    singleflight.Group
}

var _ Resolver = (*PlacementResolver)(nil)

// NewPlacementResolver fails on a nil store (a boot error, never "allow").
func NewPlacementResolver(store ControlStore, o Options) (*PlacementResolver, error) {
	if store == nil {
		return nil, errors.New("tenancy: NewPlacementResolver needs a ControlStore")
	}
	o = o.withDefaults()
	return &PlacementResolver{store: store, o: o, c: newCache(o.MaxEntries)}, nil
}

func (r *PlacementResolver) Resolve(ctx context.Context, ws uuid.UUID) (Placement, error) {
	if ws == uuid.Nil {
		return Placement{}, ErrUnknownTenant
	}
	return r.get(ctx, ws, "")
}

func (r *PlacementResolver) BySlug(ctx context.Context, slug string) (Placement, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return Placement{}, ErrUnknownTenant
	}
	return r.get(ctx, uuid.Nil, slug)
}

// ResolveAtLeast is Resolve for a caller that knows a newer epoch (a queue attribute, the authorizer context): a cached placement with a
// lower epoch is refetched first (multi-company-deployment.md 4.3).
func (r *PlacementResolver) ResolveAtLeast(ctx context.Context, ws uuid.UUID, epoch int64) (Placement, error) {
	var p Placement
	var err error
	for range 2 {
		r.c.invalidate(ws, epoch)
		if p, err = r.Resolve(ctx, ws); err != nil || p.Epoch >= epoch {
			return p, err
		}
		// A fetch that began before the epoch bump may have been joined: forget it and read again once. A second miss means the control
		// plane itself lags; the caller gets that row and the fence stays authoritative.
		r.sf.Forget("id:" + ws.String())
	}
	return p, nil
}

// Invalidate drops a cached placement older than atLeastEpoch (atLeastEpoch <= 0 drops it whatever its epoch) and any negative entry.
func (r *PlacementResolver) Invalidate(ws uuid.UUID, atLeastEpoch int64) {
	r.c.invalidate(ws, atLeastEpoch)
}

// List is served by the control plane every time: fan-out is rare and must not act on a cached view.
func (r *PlacementResolver) List(ctx context.Context, f ListFilter) ([]Placement, error) {
	ctx, cancel := context.WithTimeout(ctx, r.o.FetchTimeout)
	defer cancel()
	out, err := r.store.List(ctx, f)
	if err != nil {
		return nil, errors.Join(ErrControlUnavailable, err)
	}
	return out, nil
}
