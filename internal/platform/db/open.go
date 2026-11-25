package db

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// ErrProfile: the DSN set does not match the role/pool matrix of the profile (api has no system pool, migrate has only MigrateDSN).
var ErrProfile = errors.New("db: DSN set does not match the profile")

// ErrNoPlacement: with Config.Router set (multi_db) every WithTx needs TxOptions.Placement and Read has no placement to route by.
var ErrNoPlacement = errors.New("db: placement required in multi_db mode")

// impl is the single-database DB. Binding rules it implements: every tenant transaction starts with one app.set_context statement on the
// draqen_app pool; the GUC is a bug guard, the boundary is the NOBYPASSRLS role and nullif-form RLS (DEC-1), so a context-less tenant
// transaction is refused in Go (ErrNoActor) and an empty GUC yields zero rows in the database. System transactions use the draqen_system
// pool without tenant GUCs; tenant work from a worker claim is the two-step helper of U60 (SET LOCAL ROLE draqen_app, then set_context).
// DB issues nothing between the last statement of fn and COMMIT and takes no row lock itself, so NextSyncID stays the last lock (DEC-2).
type impl struct {
	cfg             Config
	clk             clock.Clock
	primary, system pool
	auth            pool
	limits          txLimits
	roles           rolesCheck
	graphAudit      func(context.Context, Querier) error // AssertRoleGraph in production; tests with fake pools leave it nil
	rnd             func() float64
	sleep           func(context.Context, time.Duration) error
	wakeRetries     atomic.Int64
}

// Open validates the config, builds the pools the profile permits and returns a DB. It never dials: pools connect on first use.
// Zero numeric fields take the Lambda-shaped defaults of the mode table (FromEnv fills the container shape). With Config.Router set
// (tenancy.mode = multi_db) the DSN fields must be empty and the DB routes by TxOptions.Placement.
func Open(ctx context.Context, cfg Config, clk clock.Clock) (DB, error) {
	c, err := normalize(cfg)
	if err != nil {
		return nil, err
	}
	if c.Router != nil {
		return &routed{r: c.Router, mode: c.Mode, profile: c.Profile}, nil
	}
	if clk == nil {
		clk = clock.System()
	}
	d := &impl{cfg: c, clk: clk, limits: limitsFor(c.Profile, c.StmtTimeout), rnd: clock.Jitter, graphAudit: AssertRoleGraph}
	var errs []error
	mk := func(dsn string, r Role) pool {
		if dsn == "" {
			return nil
		}
		pc, err := buildPoolConfig(c, dsn, r)
		errs = append(errs, err)
		if err != nil {
			return nil
		}
		return &lazyPool{cfg: pc}
	}
	d.primary = mk(c.AppDSN, RoleApp)
	if c.Profile == ProfileMigrate {
		d.primary = mk(c.MigrateDSN, RoleMigrate)
	}
	d.system, d.auth = mk(c.SystemDSN, RoleSystem), mk(c.AuthDSN, RoleAuth)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return d, nil
}

func normalize(c Config) (Config, error) {
	var err error
	if c.Mode, err = ParseMode(string(c.Mode)); err != nil {
		return c, err
	}
	if c.Profile, err = ParseProfile(string(c.Profile)); err != nil {
		return c, err
	}
	t := defaultsFor(c.Mode, c.Profile, true)
	c.PoolMax, c.ConnMaxLife, c.ConnMaxIdle = orI(c.PoolMax, t.PoolMax), orD(c.ConnMaxLife, t.ConnLife), orD(c.ConnMaxIdle, t.ConnIdle)
	c.StmtTimeout, c.ConnectTimeout = orD(c.StmtTimeout, t.Stmt), orD(c.ConnectTimeout, t.Connect)
	c.AcquireTimeout = orD(c.AcquireTimeout, t.Acquire)
	if c.WakeRetries == 0 {
		c.WakeRetries = t.Wake
	}
	if c.PoolMin < 0 || c.PoolMin > c.PoolMax || c.WakeRetries < 0 {
		return c, errors.New("db: pool or retry bounds are inconsistent")
	}
	return c, checkDSNSet(c)
}

func checkDSNSet(c Config) error {
	has := func(s ...string) (n int) {
		for _, v := range s {
			if v != "" {
				n++
			}
		}
		return
	}
	dsns := has(c.AppDSN, c.SystemDSN, c.AuthDSN, c.MigrateDSN)
	switch {
	case c.Router != nil && dsns > 0:
		return errors.New("db: Router replaces the DSN fields; set one or the other")
	case c.Router != nil:
		return nil
	case c.Profile == ProfileAPI && (c.AppDSN == "" || c.SystemDSN != "" || c.MigrateDSN != ""):
		return ErrProfile
	case (c.Profile == ProfileWorker || c.Profile == ProfileScheduler) && (c.AppDSN == "" || c.SystemDSN == "" || c.MigrateDSN != ""):
		return ErrProfile
	case c.Profile == ProfileMigrate && (c.MigrateDSN == "" || has(c.AppDSN, c.SystemDSN, c.AuthDSN) > 0):
		return ErrProfile
	case c.Profile == ProfileTest && c.AppDSN == "":
		return ErrProfile
	}
	return nil
}

func orD(v, def time.Duration) time.Duration {
	if v == 0 {
		return def
	}
	return v
}

func orI(v, def int32) int32 {
	if v == 0 {
		return def
	}
	return v
}

func (d *impl) Close() {
	for _, p := range []pool{d.primary, d.system, d.auth} {
		if p != nil {
			p.close()
		}
	}
}
