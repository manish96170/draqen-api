package bootstrap

import (
	"fmt"

	"github.com/manish96170/draqen-api/internal/platform/db"
)

// rule says whether a profile may, must or must not hold a pool.
type rule uint8

const (
	no rule = iota
	optional
	required
)

// Pools is the role/pool matrix of one profile (F00 2.2): which DSNs it must, may and must not hold. It mirrors db.Open's own check so a
// bad environment is reported here with every variable named, before any pool is built.
type Pools struct{ App, System, Auth, Migrate rule }

// PoolsFor returns the matrix row of p: api = app (+ auth); worker and scheduler = app + system (+ auth); migrate = migrate only; test = app.
func PoolsFor(p Profile) (Pools, error) {
	switch p {
	case db.ProfileAPI:
		return Pools{App: required, Auth: optional}, nil
	case db.ProfileWorker, db.ProfileScheduler:
		return Pools{App: required, System: required, Auth: optional}, nil
	case db.ProfileMigrate:
		return Pools{Migrate: required}, nil
	case db.ProfileTest:
		return Pools{App: required, System: optional, Auth: optional}, nil
	}
	return Pools{}, fmt.Errorf("bootstrap: unknown profile %q", p)
}

type dsnVar struct {
	env  string
	rule func(Pools) rule
	set  func(*db.Config, string)
	get  func(db.Config) string
}

var dsnVars = []dsnVar{
	{"DB_APP_DSN", func(p Pools) rule { return p.App }, func(c *db.Config, v string) { c.AppDSN = v }, func(c db.Config) string { return c.AppDSN }},
	{"DB_SYSTEM_DSN", func(p Pools) rule { return p.System }, func(c *db.Config, v string) { c.SystemDSN = v }, func(c db.Config) string { return c.SystemDSN }},
	{"DB_AUTH_DSN", func(p Pools) rule { return p.Auth }, func(c *db.Config, v string) { c.AuthDSN = v }, func(c db.Config) string { return c.AuthDSN }},
	{"DB_MIGRATE_DSN", func(p Pools) rule { return p.Migrate }, func(c *db.Config, v string) { c.MigrateDSN = v }, func(c db.Config) string { return c.MigrateDSN }},
}
