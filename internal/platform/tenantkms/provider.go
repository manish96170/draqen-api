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

// ErrUnknownGen is returned for a generation that does not exist for the company.
var ErrUnknownGen = errors.New("tenantkms: unknown generation")

// Config builds a Provider. Box and Store are required (no default: a missing key custody must not fall back to something weaker).
// SharedKEK is the KEK id for placements with KMSMode "shared_kek"; "company_cmk" placements use Placement.KMSKeyRef. TTL is the time a
// plain data key stays cached: 0 means MaxDEKTTL, negative or above MaxDEKTTL is an error.
type Config struct {
	Box       keybox.Box
	Store     Store
	Clock     clock.Clock
	SharedKEK string
	TTL       time.Duration
}

// New returns a Provider that implements the Provider interface of api.go (see Service).
func New(cfg Config) (*Service, error) {
	if cfg.Box == nil || cfg.Store == nil {
		return nil, ports.Invalid("tenantkms", "New", "box and store are required")
	}
	if cfg.TTL < 0 || cfg.TTL > MaxDEKTTL {
		return nil, ports.Invalid("tenantkms", "New", "ttl")
	}
	if cfg.TTL == 0 {
		cfg.TTL = MaxDEKTTL
	}
	if cfg.Clock == nil {
		cfg.Clock = clock.System()
	}
	return &Service{cfg: cfg, sem: make(chan struct{}, 1)}, nil
}

// Service is the Provider implementation. Plain data keys are cached for Config.TTL and wiped on expiry, rotation and shred.
// A Shred in another process reaches this one within TTL (the cached key is the only thing it can still open with).
type Service struct {
	cfg      Config
	sem      chan struct{}
	cache    dekCache
	shredded sync.Map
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
