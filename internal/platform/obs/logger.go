package obs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"

	"go.opentelemetry.io/otel/trace"

	"github.com/google/uuid"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
)

// Config (unapproved addition) is the process observability setup. Zero values are safe: stderr, DefaultLevel, the clock of the context.
// Release and Stage are the log fields of the same name (F00 section 12).
type Config struct {
	Out            io.Writer
	Release, Stage string
	Level          func() Level
	Clock          clock.Clock
}

type routeKey struct{}

// WithRoute records the route template for the log field "route" (unapproved addition: reqctx has no route field).
func WithRoute(ctx context.Context, route string) context.Context {
	return context.WithValue(ctx, routeKey{}, route)
}

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// Core (unapproved addition) builds loggers over one shared, locked writer.
type Core struct {
	h              *levelHandler
	release, stage string
}

// NewCore (unapproved addition) builds a Core from cfg.
func NewCore(cfg Config) *Core {
	out := cfg.Out
	if out == nil {
		out = os.Stderr
	}
	lvl := cfg.Level
	if lvl == nil {
		lvl = StaticLevel(DefaultLevel)
	}
	inner := slog.NewJSONHandler(&lockedWriter{w: out}, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: replaceAttr})
	return &Core{h: &levelHandler{inner: inner, level: lvl, clk: cfg.Clock}, release: cfg.Release, stage: cfg.Stage}
}

// Logger returns a JSON logger bound to the fields of ctx: request_id, trace_id, workspace_id, user_id, actor_type, member_type, route,
// chain_id, chain_depth, release and stage. Zero ids are omitted. Trusted fields come only from ctx; every caller attribute, group and the message pass the fail-closed policy (log_policy.go),
// and "cost" is the live request accumulator read at each record.
func (c *Core) Logger(ctx context.Context) *slog.Logger {
	return slog.New(c.h.bound(ctxAttrs(ctx, c.release, c.stage), reqctx.MetaFrom(ctx).Cost))
}

func ctxAttrs(ctx context.Context, release, stage string) []slog.Attr {
	m := reqctx.MetaFrom(ctx)
	a, _ := reqctx.ActorFrom(ctx)
	var at []slog.Attr
	add := func(k, v string) {
		if v != "" {
			at = append(at, slog.String(k, RedactString(v)))
		}
	}
	addID := func(k string, id uuid.UUID) {
		if id != uuid.Nil {
			at = append(at, slog.String(k, id.String()))
		}
	}
	add("request_id", m.RequestID)
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() {
		at = append(at, slog.String("trace_id", sc.TraceID().String()))
	}
	addID("workspace_id", a.WorkspaceID)
	addID("user_id", a.UserID)
	add("actor_type", string(a.ActorType))
	add("member_type", string(a.MemberType))
	if r, ok := ctx.Value(routeKey{}).(string); ok {
		add("route", r)
	}
	addID("chain_id", m.ChainID)
	if m.ChainID != uuid.Nil {
		at = append(at, slog.Int("chain_depth", m.ChainDepth))
	}
	add("release", release)
	add("stage", stage)
	return at
}

var current coreHolder

// Configure installs cfg for Logger and CurrentLevel. Call once at boot.
func Configure(cfg Config) {
	c := cfg
	global.Store(&c)
	current.store(NewCore(cfg))
}

// Logger is the process logger (F00 2.2): a Core built from the Configure call, or from a zero Config before it.
func Logger(ctx context.Context) *slog.Logger { return current.load().Logger(ctx) }
