package obs

import (
	"io"

	"go.opentelemetry.io/otel/trace"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

// Option configures New and Init (F27 I10).
type Option func(*config)

// WithLevel fixes the level; it wins over OBS_LEVEL.
func WithLevel(l Level) Option {
	return func(c *config) {
		if !l.Valid() {
			c.errs = append(c.errs, &OptionError{"WithLevel", "invalid level"})
			return
		}
		c.level = StaticLevel(l)
	}
}

// WithLevelFunc sets a live level source, for example Reloader.Current (U23 wires the reloader).
func WithLevelFunc(f func() Level) Option {
	return func(c *config) {
		if f == nil {
			c.errs = append(c.errs, &OptionError{"WithLevelFunc", "nil level function"})
			return
		}
		c.level = f
	}
}

// WithWriter sets the log and EMF destination (default stdout).
func WithWriter(w io.Writer) Option {
	return func(c *config) {
		if w == nil {
			c.errs = append(c.errs, &OptionError{"WithWriter", "nil writer"})
			return
		}
		c.out = w
	}
}

// WithClock sets the clock for log timestamps and EMF timestamps.
func WithClock(clk clock.Clock) Option {
	return func(c *config) {
		if clk == nil {
			c.errs = append(c.errs, &OptionError{"WithClock", "nil clock"})
			return
		}
		c.clk = clk
	}
}

// WithService sets the log field service (function role: api, worker-events, scheduler ...).
func WithService(s string) Option {
	return func(c *config) {
		if !reName.MatchString(s) {
			c.errs = append(c.errs, &OptionError{"WithService", "service must match " + reName.String()})
			return
		}
		c.service = s
	}
}

// WithStage sets the log field stage and, with it, the EMF namespace Draqen/<stage>. It must be one of Stages (the deploy config enum, and
// the only namespaces the permission boundary lets PutMetricData write). New requires it.
func WithStage(s string) Option {
	return func(c *config) {
		if !validStage(s) {
			c.errs = append(c.errs, &OptionError{"WithStage", "stage must be one of dev, staging, prod"})
			return
		}
		c.stage = s
	}
}

// WithRelease sets the log field release.
func WithRelease(s string) Option {
	return func(c *config) {
		if s == "" {
			c.errs = append(c.errs, &OptionError{"WithRelease", "empty release"})
			return
		}
		c.release = s
	}
}

// WithOTel turns tracing on or off, overriding OBS_OTEL. Tracing stays off unless a provider is also injected (WithTracerProvider).
func WithOTel(enabled bool) Option { return func(c *config) { c.otel = &enabled } }

// WithTracerProvider injects the OTel provider used when tracing is enabled. The package pulls in no SDK.
func WithTracerProvider(tp trace.TracerProvider) Option {
	return func(c *config) {
		if tp == nil {
			c.errs = append(c.errs, &OptionError{"WithTracerProvider", "nil provider"})
			return
		}
		c.tp = tp
	}
}

// WithGetenv replaces os.Getenv for OBS_LEVEL and OBS_OTEL (tests).
func WithGetenv(f func(string) string) Option {
	return func(c *config) {
		if f == nil {
			c.errs = append(c.errs, &OptionError{"WithGetenv", "nil getenv"})
			return
		}
		c.getenv = f
	}
}

// OptionError is the typed error New returns for an explicitly provided invalid option value.
type OptionError struct{ Option, Reason string }

func (e *OptionError) Error() string { return "obs: " + e.Option + ": " + e.Reason }
