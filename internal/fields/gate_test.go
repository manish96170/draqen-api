package fields_test

import (
	"context"
	"sync"

	"github.com/manish96170/draqen-api/internal/platform/authz"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

type gate struct {
	authz.Authorizer
	mu   sync.Mutex
	deny map[string]bool
	seen []string
}

func (g *gate) Require(_ context.Context, _ reqctx.Actor, atom string, _ authz.Scope, _ bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seen = append(g.seen, atom)
	if g.deny[atom] {
		return errDenied
	}
	return nil
}

type denied struct{}

func (denied) Error() string { return "denied" }

var errDenied = denied{}
