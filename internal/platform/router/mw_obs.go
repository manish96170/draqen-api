package router

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/obs"
)

func routeLabels(r *Request) (op, pattern string) {
	if r.Route == nil {
		return "unmatched", "unmatched"
	}
	return r.Route.OperationID, r.Route.Pattern
}

// obsMW (3) records one count and one timing per request (dims: operation, method, status) and, from Standard up, one log line and a trace
// span; Full adds the workspace and body size. Logs carry the route template, never the raw path, query, headers or any credential.
func obsMW(d Deps) Middleware {
	clk := d.Clock
	if clk == nil {
		clk = clock.System()
	}
	return func(next Handler) Handler {
		return func(ctx context.Context, r *Request) (*Response, error) {
			start, done := clk.Now(), func(int) {}
			if d.Level >= obs.Standard && d.Trace != nil {
				ctx, done = d.Trace(ctx, "http.request")
			}
			resp, err := next(ctx, r)
			resp = settle(d, r, resp, err)
			elapsed := clk.Now().Sub(start)
			done(resp.Status)
			op, pattern := routeLabels(r)
			if d.Metrics != nil {
				dims := []obs.Dim{{Key: "operation", Value: op}, {Key: "method", Value: r.Method}, {Key: "status", Value: strconv.Itoa(resp.Status)}}
				d.Metrics.Count(ctx, "http.requests", 1, dims...)
				d.Metrics.Timing(ctx, "http.request_duration", elapsed, dims...)
			}
			if d.Level >= obs.Standard {
				logRequest(ctx, d, r, resp.Status, elapsed, op, pattern)
			}
			return resp, nil
		}
	}
}

func logRequest(ctx context.Context, d Deps, r *Request, status int, elapsed time.Duration, op, pattern string) {
	attrs := []any{"request_id", r.Meta.RequestID, "method", r.Method, "route", pattern, "operation_id", op, "status", status,
		"duration_ms", float64(elapsed.Microseconds()) / 1000}
	if d.Level >= obs.Full {
		if r.Actor.WorkspaceID != uuid.Nil {
			attrs = append(attrs, "workspace_id", r.Actor.WorkspaceID.String())
		}
		attrs = append(attrs, "request_bytes", r.ContentLength)
	}
	lvl := slog.LevelInfo
	if status >= 500 {
		lvl = slog.LevelError
	} else if status >= 400 {
		lvl = slog.LevelWarn
	}
	d.log().Log(ctx, lvl, "http request", attrs...)
}
