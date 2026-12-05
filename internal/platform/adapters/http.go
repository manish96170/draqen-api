package adapters

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/pprof"
	"time"
)

// FlushTimeout bounds the closing flush after the drain, on a context of its own.
const FlushTimeout = 5 * time.Second

// ShutdownTimeout is the graceful drain of cmd/server after SIGTERM (F00 8.11).
const ShutdownTimeout = 25 * time.Second

var ErrPprofAddr = errors.New("adapters: pprof listens on a loopback address only")

// HTTPOptions: Flush runs after the drain (usage, limiter, relay). PprofAddr is empty unless PPROF=true; it must be loopback.
type HTTPOptions struct {
	Shutdown  time.Duration // default ShutdownTimeout
	Flush     func(ctx context.Context)
	PprofAddr string
}

// Pprof returns the profiling mux (own mux, never http.DefaultServeMux).
func Pprof() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("/debug/pprof/", pprof.Index)
	m.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	m.HandleFunc("/debug/pprof/profile", pprof.Profile)
	m.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	m.HandleFunc("/debug/pprof/trace", pprof.Trace)
	return m
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Serve runs srv on ln until ctx ends (cmd/server passes a context cancelled by SIGTERM), drains for Shutdown, then flushes. It returns
// the serve error, the drain error or nil. /v1/health is a route of the router table, not of this adapter.
func Serve(ctx context.Context, srv *http.Server, ln net.Listener, o HTTPOptions) error {
	if o.PprofAddr != "" && !loopback(o.PprofAddr) {
		return ErrPprofAddr
	}
	errc := make(chan error, 2)
	go func() { errc <- srv.Serve(ln) }()
	var pp *http.Server
	if o.PprofAddr != "" {
		pp = &http.Server{Addr: o.PprofAddr, Handler: Pprof(), ReadHeaderTimeout: 10 * time.Second}
		go func() { errc <- pp.ListenAndServe() }()
	}
	var err error
	select {
	case err = <-errc:
	case <-ctx.Done():
	}
	d := o.Shutdown
	if d <= 0 {
		d = ShutdownTimeout
	}
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), d)
	defer cancel()
	derr := srv.Shutdown(sctx)
	if pp != nil {
		_ = pp.Shutdown(sctx)
	}
	if o.Flush != nil {
		// the drain budget may be spent (a request that never ended), so the flush gets its own bounded context
		fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), FlushTimeout)
		defer fcancel()
		o.Flush(fctx)
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return errors.Join(err, derr)
}
