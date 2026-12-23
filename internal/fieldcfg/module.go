package fieldcfg

import "github.com/manish96170/draqen-api/internal/platform/bootstrap"

// Module (name fields-recompute) registers the fields.recompute job. The create-config and field-config handlers (internal/fields/http) are
// not mounted: see that package.
type Module struct{}

// Name is the module name.
func (Module) Name() string { return "fields-recompute" }

// Register builds the cache over the app database and registers the job.
func (Module) Register(app *bootstrap.App) error {
	if app.Jobs == nil {
		return ErrBadRecompute
	}
	cache, err := NewCache(app.DB, PgCacheStore{}, &Service{Loader: PgLoader{}})
	if err != nil {
		return err
	}
	job, err := NewRecomputeJob(RecomputeJob{DB: app.DB, Combos: PgCombos{}, Cache: cache, Store: PgCacheStore{}})
	if err != nil {
		return err
	}
	job.Register(app.Jobs)
	return nil
}
