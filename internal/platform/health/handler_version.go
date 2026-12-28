package health

//authz:public public operational endpoint (x-auth public, RULE-7); returns no tenant data

import (
	"context"
	"github.com/manish96170/draqen-api/internal/platform/clock"
	"net/http"
	"sync"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/db"
	"github.com/manish96170/draqen-api/internal/platform/router"
	"github.com/manish96170/draqen-api/internal/platform/transports"
)

// Info is the static build information of a process.
type Info struct {
	Release, GitSHA, BuiltAt, MinUIVersion, Stage, APIVersion string
	Transports                                                transports.Transports
}

// schemaTTL bounds how often getVersion asks the database for the schema version (the response is cacheable for 30 s anyway).
const schemaTTL = 30 * time.Second

type versionBody struct {
	Version       string                `json:"version"`
	APIVersion    string                `json:"api_version"`
	GitSHA        string                `json:"git_sha"`
	BuiltAt       string                `json:"built_at,omitempty"`
	MinCompatible string                `json:"min_compatible_release,omitempty"`
	Commit        string                `json:"commit"`
	SchemaVersion *int64                `json:"schema_version,omitempty"`
	MinUIVersion  string                `json:"min_ui_version,omitempty"`
	Stage         string                `json:"stage,omitempty"`
	Transports    transports.Transports `json:"transports"`
}

// Version is getVersion: the F00 fields unchanged plus the additive F27 fields. schema_version comes from p (nil p omits it), cached for
// schemaTTL, and is left out when the database is unreachable so the endpoint never fails or waits long.
func Version(in Info, p db.Prober, now func() time.Time) router.Handler {
	if now == nil {
		now = clock.System().Now
	}
	var mu sync.Mutex
	var cached *int64
	var at time.Time
	schema := func(ctx context.Context) *int64 {
		if p == nil {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if !at.IsZero() && now().Sub(at) < schemaTTL {
			return cached
		}
		cached = nil
		pctx, cancel := context.WithTimeout(ctx, ReadyTimeout)
		defer cancel()
		if st := p.Probe(pctx); st.Reachable {
			v := SchemaVersion(st)
			cached = &v
		}
		at = now()
		return cached
	}
	return func(ctx context.Context, _ *router.Request) (*router.Response, error) {
		b := versionBody{Version: in.Release, APIVersion: in.APIVersion, GitSHA: in.GitSHA, BuiltAt: in.BuiltAt, Commit: in.GitSHA,
			MinUIVersion: in.MinUIVersion, Stage: in.Stage, Transports: in.Transports, SchemaVersion: schema(ctx)}
		resp := &router.Response{Status: http.StatusOK, Body: b, Headers: http.Header{}}
		resp.Headers.Set("Cache-Control", "public, max-age=30")
		return resp, nil
	}
}
