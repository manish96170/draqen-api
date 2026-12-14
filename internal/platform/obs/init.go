package obs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync/atomic"

	"go.opentelemetry.io/otel/trace"

	"github.com/manish96170/draqen-api/internal/platform/clock"
)

type config struct {
	out                         io.Writer
	level                       func() Level
	clk                         clock.Clock
	service, stage, release, ns string
	otel                        *bool
	tp                          trace.TracerProvider
	getenv                      func(string) string
}

// Option configures New and Init (F27 I10).
type Option func(*config)

// WithLevel fixes the level; it wins over OBS_LEVEL.
func WithLevel(l Level) Option { return func(c *config) { c.level = StaticLevel(l) } }

// WithLevelFunc sets a live level source, for example Reloader.Current (U23 wires the reloader).
func WithLevelFunc(f func() Level) Option { return func(c *config) { c.level = f } }

// WithWriter sets the log and EMF destination (default stdout).
func WithWriter(w io.Writer) Option { return func(c *config) { c.out = w } }

// WithClock sets the clock for log timestamps and EMF timestamps.
func WithClock(clk clock.Clock) Option { return func(c *config) { c.clk = clk } }

// WithService sets the log field service (function role: api, worker-events, scheduler ...).
func WithService(s string) Option { return func(c *config) { c.service = s } }

// WithStage sets the log field stage and the default EMF namespace Draqen/<stage>.
func WithStage(s string) Option { return func(c *config) { c.stage = s } }

// WithRelease sets the log field release.
func WithRelease(s string) Option { return func(c *config) { c.release = s } }

// WithNamespace overrides the EMF namespace.
func WithNamespace(ns string) Option { return func(c *config) { c.ns = ns } }

// WithOTel turns tracing on or off, overriding OBS_OTEL. Tracing stays off unless a provider is also injected (WithTracerProvider).
func WithOTel(enabled bool) Option { return func(c *config) { c.otel = &enabled } }

// WithTracerProvider injects the OTel provider used when tracing is enabled. The package pulls in no SDK.
func WithTracerProvider(tp trace.TracerProvider) Option { return func(c *config) { c.tp = tp } }

// WithGetenv replaces os.Getenv for OBS_LEVEL and OBS_OTEL (tests).
func WithGetenv(f func(string) string) Option { return func(c *config) { c.getenv = f } }

// Obs is the logger, metrics and tracing of one process.
type Obs struct {
	// Metrics writes EMF lines (level gated by U22).
	Metrics Metrics
	cfg     Config
	core    *Core
	service string
	cold    atomic.Bool
	tp      trace.TracerProvider
	otel    bool
}

// New builds an Obs without touching package state. The level comes from WithLevel, else OBS_LEVEL (an unknown value is an error), else
// DefaultLevel (Minimal). OTel is off unless WithOTel(true) or OBS_OTEL=1 and a provider is injected.
func New(opts ...Option) (*Obs, error) {
	c := &config{getenv: os.Getenv}
	for _, o := range opts {
		o(c)
	}
	if c.level == nil {
		l := DefaultLevel
		if v := c.getenv("OBS_LEVEL"); v != "" {
			var err error
			if l, err = ParseLevel(v); err != nil {
				return nil, err
			}
		}
		c.level = StaticLevel(l)
	}
	if c.out == nil {
		c.out = os.Stdout
	}
	o := &Obs{service: c.service, Metrics: newMetrics(c),
		cfg: Config{Out: c.out, Release: c.release, Stage: c.stage, Level: c.level, Clock: c.clk}}
	o.core = NewCore(o.cfg)
	o.tp, o.otel = newOTel(c)
	if wantOTel(c) && !o.otel {
		o.Logger(context.Background()).Warn("obs: otel requested but no tracer provider injected, tracing stays off", "reason", "no_provider")
	}
	return o, nil
}

// Init is New plus installing the process-wide logger, level and tracer (obs.Logger, obs.Span, CurrentLevel). Call it once from main;
// the returned function shuts the injected provider down when it supports it.
func Init(opts ...Option) (*Obs, func(context.Context) error, error) {
	o, err := New(opts...)
	if err != nil {
		return nil, nil, err
	}
	Configure(o.cfg)
	if o.otel {
		SetTracerProvider(o.tp)
	} else {
		SetTracerProvider(nil)
	}
	return o, o.shutdown, nil
}

// Logger returns the request logger: the U22 logger (request, trace and actor fields) plus service, cold_start and aws_request_id.
func (o *Obs) Logger(ctx context.Context) *slog.Logger {
	l := o.core.Logger(ctx)
	at := []any{}
	if o.service != "" {
		at = append(at, FieldService, o.service)
	}
	if cold, ok := ctx.Value(coldKey{}).(bool); ok {
		at = append(at, FieldColdStart, cold)
	}
	if id, ok := ctx.Value(awsReqKey{}).(string); ok && id != "" {
		at = append(at, FieldAWSRequestID, id)
	}
	return l.With(at...)
}

// OTelEnabled reports whether tracing is on (a provider is injected and tracing was requested).
func (o *Obs) OTelEnabled() bool { return o.otel }

func (o *Obs) shutdown(ctx context.Context) error {
	if s, ok := o.tp.(interface{ Shutdown(context.Context) error }); ok && o.otel {
		return s.Shutdown(ctx)
	}
	return nil
}
