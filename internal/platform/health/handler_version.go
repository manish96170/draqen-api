package health

//authz:public public operational endpoint (x-auth public, RULE-7); returns no tenant data

import (
	"context"
	"net/http"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/manish96170/draqen-api/internal/platform/clock"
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

// schemaFailTTL is the negative cache of a failed probe.
const schemaFailTTL = 2 * time.Second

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
	var (
		mu     sync.Mutex
		cached *int64
		until  time.Time
		sf     singleflight.Group
	)
	schema := func(ctx context.Context) *int64 {
		if p == nil {
			return nil
		}
		mu.Lock()
		if now().Before(until) {
			c := cached
			mu.Unlock()
			return c
		}
		mu.Unlock()
		v, _, _ := sf.Do("schema", func() (any, error) {
			pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ReadyTimeout)
			defer cancel()
			var out *int64
			ttl := schemaFailTTL // a failed probe is retried soon
			if st := p.Probe(pctx); st.Reachable && pctx.Err() == nil {
				n := SchemaVersion(st)
				out, ttl = &n, schemaTTL
			}
			mu.Lock()
			cached, until = out, now().Add(ttl)
			mu.Unlock()
			return out, nil
		})
		return v.(*int64)
	}
	return func(ctx context.Context, _ *router.Request) (*router.Response, error) {
		b := versionBody{Version: in.Release, APIVersion: in.APIVersion, GitSHA: in.GitSHA, BuiltAt: in.BuiltAt, Commit: in.GitSHA,
			MinUIVersion: in.MinUIVersion, Stage: in.Stage, Transports: in.Transports, SchemaVersion: schema(ctx)}
		resp := &router.Response{Status: http.StatusOK, Body: b, Headers: http.Header{}}
		resp.Headers.Set("Cache-Control", "public, max-age=30")
		return resp, nil
	}
}
