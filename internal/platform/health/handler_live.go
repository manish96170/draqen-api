package health

//authz:public public operational endpoint (x-auth public, RULE-7); returns no tenant data

import (
	"context"
	"net/http"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

// Live is getHealth: no I/O (RULE-6). The body keeps the F00 shape.
func Live(release string) router.Handler {
	body := map[string]string{"status": "ok", "version": release}
	return func(context.Context, *router.Request) (*router.Response, error) {
		return &router.Response{Status: http.StatusOK, Body: body}, nil
	}
}
