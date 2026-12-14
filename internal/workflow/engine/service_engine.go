package engine

import (
	"github.com/manish96170/draqen-api/internal/gates"
)

// Deps are the ports of the Service.
type Deps struct {
	Repo     Repo
	Epochs   Epochs
	Mode     ModeSource
	Holdings HoldingsReader
	Gates    gates.Evaluator
}

// Service is the Engine and the AclReader. It holds only the process cache; every other state is read from the transaction it is given.
type Service struct {
	d     Deps
	cache *cache
}

var (
	_ Engine    = (*Service)(nil)
	_ AclReader = (*Service)(nil)
)

func New(d Deps) (*Service, error) {
	if d.Repo == nil || d.Epochs == nil || d.Mode == nil || d.Holdings == nil || d.Gates == nil {
		return nil, ErrBadDeps
	}
	return &Service{d: d, cache: newCache()}, nil
}
