package obs

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type coreHolder struct {
	p atomic.Pointer[Core]
}

func (a *coreHolder) store(c *Core) { a.p.Store(c) }

func (a *coreHolder) load() *Core {
	if c := a.p.Load(); c != nil {
		return c
	}
	a.p.CompareAndSwap(nil, NewCore(Config{}))
	return a.p.Load()
}

// levelHandler applies the live level (Minimal: warn and above, Standard: info, Full: debug) and stamps the record time from the clock.
type levelHandler struct {
	inner slog.Handler
	level func() Level
	clk   clock.Clock
}

func (h *levelHandler) min() slog.Level {
	switch h.level().orDefault() {
	case Minimal:
		return slog.LevelWarn
	case Full:
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

func (h *levelHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.min() }

func (h *levelHandler) Handle(ctx context.Context, r slog.Record) error {
	if h.clk != nil {
		r.Time = h.clk.Now()
	} else {
		r.Time = clock.From(ctx).Now()
	}
	return h.inner.Handle(ctx, r)
}

func (h *levelHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return &levelHandler{inner: h.inner.WithAttrs(a), level: h.level, clk: h.clk}
}

func (h *levelHandler) WithGroup(n string) slog.Handler {
	return &levelHandler{inner: h.inner.WithGroup(n), level: h.level, clk: h.clk}
}

// replaceAttr renames time to ts, lower-cases level and redacts every other value (key rules apply to attribute keys).
func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 {
		switch a.Key {
		case slog.TimeKey:
			a.Key = "ts"
			return a
		case slog.LevelKey:
			a.Value = slog.StringValue(lowerLevel(a.Value.Any()))
			return a
		case slog.MessageKey:
			a.Value = slog.StringValue(RedactString(a.Value.String()))
			return a
		}
	}
	a.Value = a.Value.Resolve()
	switch a.Value.Kind() {
	case slog.KindGroup:
		return a
	case slog.KindTime, slog.KindDuration, slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindBool:
		if !keyHas(a.Key, secretKeys) {
			return a
		}
	}
	a.Value = slog.AnyValue(redactField(a.Key, a.Value.Any(), 0))
	return a
}

func lowerLevel(v any) string {
	if l, ok := v.(slog.Level); ok {
		switch {
		case l >= slog.LevelError:
			return "error"
		case l >= slog.LevelWarn:
			return "warn"
		case l >= slog.LevelInfo:
			return "info"
		}
	}
	return "debug"
}
