package ratelimit

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/reqctx"
	"github.com/manish96170/draqen-api/internal/platform/router"
)

// recorder is implemented by Engine; a Limiter without it settles but writes no api_usage_hourly rows.
type recorder interface{ Record(UsageEvent) }

// GateOptions: DeclaredOnly lists the operation ids that only ever cost their declared estimate (/v1/sync, SSE, POST /v1/issues/query);
// a request with ?count=true is declared-only too. Such routes write no shared state in Settle (R2-X6).
type GateOptions struct{ DeclaredOnly map[string]bool }

// Gate adapts a Limiter to router.RateGate: it resolves the subject, prices the request, admits it and settles it.
type Gate struct {
	l   Limiter
	rec recorder
	o   GateOptions
}

var _ router.RateGate = (*Gate)(nil)

func NewGate(l Limiter, o GateOptions) (*Gate, error) {
	if l == nil {
		return nil, errors.New("ratelimit: Gate needs a Limiter")
	}
	g := &Gate{l: l, o: o}
	g.rec, _ = l.(recorder)
	return g, nil
}

type state struct {
	s        Subject
	estimate float64
	denied   bool
	res      Result
}

// SubjectOf resolves who is limited: an API key to its user (or app user), OAuth to app:user, a first-party session to the ui bucket,
// anything else (no credential or no user) to the client IP. An empty IP is the shared bucket "unknown": restrictive, never unlimited.
func SubjectOf(r *router.Request) Subject {
	a, ws := r.Actor, r.Actor.WorkspaceID
	switch {
	case a.UserID == uuid.Nil && a.ActorID == uuid.Nil:
	case a.Credential.Kind == "session":
		return Subject{"ui", a.UserID.String(), ws}
	case a.Credential.Kind == "oauth":
		return Subject{"oauth_app", a.Credential.ID + ":" + a.UserID.String(), ws}
	case a.Credential.Kind == "app_user" || (a.Credential.Kind == "api_key" && a.ActorType == "app"):
		return Subject{"app_user", a.ActorID.String(), ws}
	case a.Credential.Kind == "api_key":
		return Subject{"user", a.UserID.String(), ws}
	}
	ip := "unknown"
	if r.Meta != nil && r.Meta.IP != "" {
		ip = r.Meta.IP
	}
	return Subject{"ip", ip, uuid.Nil}
}

func (g *Gate) Admit(ctx context.Context, r *router.Request) (router.Admission, error) {
	st := &state{s: SubjectOf(r), estimate: Estimate(r.Route.Cost, r.Query)}
	res, err := g.l.Admit(ctx, st.s, r.Route, st.estimate)
	st.res, st.denied = res, err != nil
	return router.Admission{Header: g.headers(r, res), State: st}, err
}

func (g *Gate) headers(r *router.Request, res Result) http.Header {
	h := Headers(res)
	if res.Endpoint != nil {
		h.Set("X-RateLimit-Endpoint-Name", r.Route.Method+" "+r.Route.Pattern)
	}
	return h
}

// Settle charges or refunds actual - declared on include-bearing list routes, and records the request for api_usage_hourly. A handler that
// reported no cost keeps the declared one: silence never refunds.
func (g *Gate) Settle(ctx context.Context, r *router.Request, a router.Admission, status int) http.Header {
	st, ok := a.State.(*state)
	if !ok {
		return nil
	}
	actual := st.estimate
	if !st.denied && len(r.Route.Cost.Includes) > 0 && !g.o.DeclaredOnly[r.Route.OperationID] && r.Query.Get("count") != "true" {
		if c := costOf(r.Meta); c > 0 {
			actual = c
		}
		g.l.Settle(ctx, st.s, actual, st.estimate)
	}
	if st.denied {
		actual = 0
	}
	if g.rec != nil && st.s.Kind != "ui" && st.s.Workspace != uuid.Nil {
		g.rec.Record(UsageEvent{Workspace: st.s.Workspace, CredID: r.Actor.ActorID, UserID: r.Actor.UserID, CredKind: credKind(st.s.Kind),
			Endpoint: r.Route.Method + " " + r.Route.Pattern, Cost: actual, Status: status})
	}
	res := st.res
	res.Complexity = actual
	return http.Header{"X-Complexity": Headers(res)["X-Complexity"]}
}

func costOf(m *reqctx.Meta) float64 {
	if m == nil || m.Cost == nil {
		return 0
	}
	return m.Cost.Total()
}

func credKind(k SubjectKind) string {
	switch k {
	case "oauth_app":
		return "oauth"
	case "ip":
		return "anonymous"
	case "app_user":
		return "app_user"
	}
	return "api_key"
}
