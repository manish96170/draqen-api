package boot

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/bootstrap"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// APIVersion is the contract major version served under /v1.
const APIVersion = "v1"

// PlatformRoutes registers the two public routes of contract/platform.yaml: getHealth and getVersion. The router refuses to mount while an
// owned route has no handler, so a binary that serves HTTP needs them. The shallow health answer holds no database call (the cold start
// dials nothing); the deep variant of F00 8.7 is not built.
type PlatformRoutes struct{ Release, GitSHA string }

func (PlatformRoutes) Name() string { return "platform" }

func (r PlatformRoutes) Register(app *bootstrap.App) error {
	app.Router.Handle("getHealth", func(context.Context, *router.Request) (*router.Response, error) {
		return &router.Response{Status: http.StatusOK, Body: map[string]string{"status": "ok", "version": r.Release}}, nil
	})
	app.Router.Handle("getVersion", func(context.Context, *router.Request) (*router.Response, error) {
		return &router.Response{Status: http.StatusOK, Body: map[string]string{"version": r.Release, "api_version": APIVersion, "git_sha": r.GitSHA}}, nil
	})
	return nil
}
