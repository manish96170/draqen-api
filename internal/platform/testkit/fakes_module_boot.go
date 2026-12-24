package testkit

import (
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/config"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

var (
	_ bootstrap.IdempotencyModule  = (*BootModule)(nil)
	_ bootstrap.ConfigDomainModule = (*BootModule)(nil)
)

// BootModule is a Module that declares idempotent replay routes and config domains for boot tests; the zero value declares none.
type BootModule struct {
	Module
	Idem    map[string]router.IdemRoute
	Domains []config.Domain
}

func (m *BootModule) IdempotencyRoutes(*bootstrap.App) map[string]router.IdemRoute { return m.Idem }

func (m *BootModule) ConfigDomains(*bootstrap.App) ([]config.Domain, error) { return m.Domains, nil }
