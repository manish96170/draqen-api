package boot

import (
	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/health"
	"github.com/manish96170/draqen-api/internal/platform/transports"
)

// APIVersion is the contract major version served under /v1.
const APIVersion = "v1"

// PlatformRoutes registers the public routes of contract/platform.yaml and contract/ops.yaml: getHealth, getHealthReady and getVersion. The
// router refuses to mount while an owned route has no handler, so a binary that serves HTTP needs them. The liveness answer holds no database
// call (the cold start dials nothing); readiness and the schema version of getVersion use the db.Prober of the app. The deep variant of F00 8.7
// is not built.
type PlatformRoutes struct {
	Release, GitSHA string
	Stage           string
	BuiltAt         string
	MinUIVersion    string
	Transports      transports.Transports
}

func (PlatformRoutes) Name() string { return "platform" }

func (r PlatformRoutes) Register(app *bootstrap.App) error {
	var prober db.Prober
	if app.DB != nil {
		prober = app.DB.Prober()
	}
	app.Router.Handle("getHealth", health.Live(r.Release))
	app.Router.Handle("getHealthReady", health.Ready(prober, nil))
	app.Router.Handle("getVersion", health.Version(health.Info{Release: r.Release, GitSHA: r.GitSHA, BuiltAt: r.BuiltAt,
		MinUIVersion: r.MinUIVersion, Stage: r.Stage, APIVersion: APIVersion, Transports: r.Transports}, prober, nil))
	return nil
}
