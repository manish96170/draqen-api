package obs

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/manish96170/draqen-api/internal/platform/clock"
	"github.com/manish96170/draqen-api/internal/platform/reqctx"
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

// levelHandler applies the live level (INFO and above at Minimal and Standard, DEBUG at Full), stamps the record time from the clock,
// sanitizes every caller attribute and group (the trusted request fields are already on inner) and appends the live request cost.
type levelHandler struct {
	inner    slog.Handler
	level    func() Level
	clk      clock.Clock
	cost     *reqctx.Cost
	pre      []slog.Attr
	preStack []slog.Attr
	groups   []string
}

func (h *levelHandler) min() slog.Level {
	if h.level().orDefault() == Full {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

func (h *levelHandler) bound(trusted []slog.Attr, cost *reqctx.Cost) *levelHandler {
	n := *h
	n.inner = h.inner.WithAttrs(trusted)
	n.cost = cost
	return &n
}

func (h *levelHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= h.min() }

func (h *levelHandler) Handle(ctx context.Context, r slog.Record) error {
	var t time.Time
	if h.clk != nil {
		t = h.clk.Now()
	} else {
		t = clock.From(ctx).Now()
	}
	nr := slog.NewRecord(t, r.Level, RedactString(r.Message), r.PC)
	nr.AddAttrs(h.pre...)
	var raw []slog.Attr
	r.Attrs(func(a slog.Attr) bool { raw = append(raw, a); return true })
	rest, stk := splitStack(raw)
	stk = keepLastStack(stk)
	if r.Level >= slog.LevelError && len(stk) == 0 {
		nr.AddAttrs(h.preStack...)
	}
	at := sanitizeAttrs(rest, len(h.groups) == 0)
	if r.Level >= slog.LevelError {
		at = append(at, sanitizeAttrs(stk, len(h.groups) == 0)...)
	}
	nr.AddAttrs(nestGroups(h.groups, at)...)
	if h.cost != nil {
		nr.AddAttrs(slog.Float64("cost", h.cost.Total()))
	}
	return h.inner.Handle(ctx, nr)
}

func (h *levelHandler) WithAttrs(a []slog.Attr) slog.Handler {
	n := *h
	rest, stk := splitStack(a)
	n.pre = append(append([]slog.Attr(nil), h.pre...), nestGroups(h.groups, sanitizeAttrs(rest, len(h.groups) == 0))...)
	if stk = keepLastStack(stk); len(stk) > 0 {
		n.preStack = nestGroups(h.groups, sanitizeAttrs(stk, len(h.groups) == 0))
	}
	return &n
}

func (h *levelHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	key := sanitizeKey(name)
	if keyHas(name, secretKeys) || isOmitKey(name) {
		key = "omitted_group"
	}
	if len(h.groups) == 0 && reservedRoot[key] {
		key = "attr_" + key
	}
	n := *h
	n.groups = append(append([]string(nil), h.groups...), key)
	return &n
}

// replaceAttr renames time to ts and lower-cases level; caller keys never reach the root as time, level or msg (see reservedRoot).
func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) != 0 {
		return a
	}
	switch a.Key {
	case slog.TimeKey:
		a.Key = "ts"
	case slog.LevelKey:
		a.Value = slog.StringValue(lowerLevel(a.Value.Any()))
	}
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
