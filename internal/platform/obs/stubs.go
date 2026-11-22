package obs

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
)

const stub = "obs: not implemented (F00-U22)"

// Logger is JSON with fields from reqctx (request_id, workspace_id, user_id, route, chain_id, trace_id ...).
func Logger(ctx context.Context) *slog.Logger { panic(stub) }

// Span is a no-op below Full.
func Span(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, func(err error)) {
	panic(stub)
}

// Redact removes secrets, tokens and emails (hashed) from log fields.
func Redact(v any) any { panic(stub) }
