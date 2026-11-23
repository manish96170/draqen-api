package tenantkms

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/ports"
	"github.com/manish96170/draqen-api/internal/platform/ports/keybox"
	"github.com/manish96170/draqen-api/internal/platform/tenancy"
)

// ErrUnknownGen is an UNAPPROVED EXTRA (owner question). It is returned for a generation that does not exist for the company.
var ErrUnknownGen = errors.New("tenantkms: unknown generation")

// Config builds a Provider. UNAPPROVED EXTRA (owner question), as are Revalidate, SweepInterval and Close. Box and Store are required (no default: a missing key custody must not fall back to something weaker).
// SharedKEK is the KEK id for placements with KMSMode "shared_kek"; "company_cmk" placements use Placement.KMSKeyRef. TTL is the time a
// plain data key stays cached: 0 means MaxDEKTTL minus SweepInterval, negative or TTL+SweepInterval above MaxDEKTTL is an error.
// Revalidate is the longest a cached key is served without re-reading the shared store for a shred: 0 (the default) checks on every
// use, so a completed Shred in any process stops all opens at once; a positive value (at most MaxDEKTTL) trades that for fewer store
// reads, and a Shred in another process then takes effect within Revalidate. SweepInterval (0 means 10s) is how often a background
// sweeper wipes expired keys; call Service.Close to stop it. A store failure always fails closed. The Store must give linearizable Loads.
type Config struct {
	Box       keybox.Box
	Store     Store
	Clock     clock.Clock
	SharedKEK string
	TTL       time.Duration

	Revalidate    time.Duration
	SweepInterval time.Duration
}

// New returns a Provider that implements the Provider interface of api.go (see Service). UNAPPROVED EXTRA (no spec text, owner question).
func New(cfg Config) (*Service, error) {
	if cfg.Box == nil || cfg.Store == nil {
		return nil, ports.Invalid("tenantkms", "New", "box and store are required")
	}
	if cfg.SweepInterval == 0 {
		cfg.SweepInterval = defaultSweep
	}
	if cfg.TTL == 0 {
		cfg.TTL = MaxDEKTTL - cfg.SweepInterval
	}
	if cfg.SweepInterval < 0 || cfg.TTL < 0 || cfg.TTL+cfg.SweepInterval > MaxDEKTTL {
		return nil, ports.Invalid("tenantkms", "New", "ttl")
	}
	if cfg.Revalidate < 0 || cfg.Revalidate > MaxDEKTTL {
		return nil, ports.Invalid("tenantkms", "New", "revalidate")
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	return &Service{cfg: cfg, sem: make(chan struct{}, 1), stop: make(chan struct{})}, nil
}

// Service is the Provider implementation. UNAPPROVED EXTRA (owner question). Plain data keys are cached for Config.TTL and wiped on expiry (by a background sweeper),
// rotation and shred. A Shred in another process stops opens here on the next use (Revalidate 0) or within Config.Revalidate.
// An operation that already passed its revocation check before Shred completed may still finish (it linearizes before the shred).
type Service struct {
	cfg      Config
	sem      chan struct{}
	cache    dekCache
	shredded sync.Map
	once     sync.Once
	close    sync.Once
	stop     chan struct{}
}

const defaultSweep = 10 * time.Second

// Close stops the background sweeper and wipes every cached key. UNAPPROVED EXTRA (no spec text, owner question).
func (s *Service) Close() {
	s.close.Do(func() { close(s.stop) })
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	for k, e := range s.cache.m {
		clear(e.key)
		delete(s.cache.m, k)
	}
}

func (s *Service) startJanitor() {
	s.once.Do(func() {
		go func() {
			t := time.NewTicker(s.cfg.SweepInterval)
			defer t.Stop()
			for {
				select {
				case <-s.stop:
					return
				case <-t.C:
					s.cache.sweep(s.cfg.Clock.Now())
				}
			}
		}()
	})
}

var _ Provider = (*Service)(nil)

func (s *Service) lock(ctx context.Context) error {
	select {
	case s.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return &ports.Error{Kind: ports.KindTimeout, Port: "tenantkms", Op: "lock", Cause: ctx.Err()}
	}
}

func (s *Service) unlock() { <-s.sem }

func (s *Service) kek(p tenancy.Placement) (string, error) {
	var id string
	switch p.KMSMode {
	case "shared_kek":
		id = s.cfg.SharedKEK
	case "company_cmk":
		id = p.KMSKeyRef
	default:
		return "", ports.Invalid("tenantkms", "kek", "unknown kms mode")
	}
	if err := keybox.ValidateKEKID(id); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) isShredded(p tenancy.Placement) bool {
	_, ok := s.shredded.Load(p.WorkspaceID)
	return ok
}

func (s *Service) markShredded(p tenancy.Placement) {
	s.shredded.Store(p.WorkspaceID, true)
	s.cache.wipe(p.WorkspaceID)
}
