package devtool

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"
)

// serveStub is the dev stub profile: it answers GET /v1/health and nothing else, so `dq dev` can be exercised while the real server
// stops at start-up for the ports that do not exist yet (WAVE1-BATCH11 open item 2). It never runs unless --stub is given.
func (e Env) serveStub(ctx context.Context, addr string) (<-chan error, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"status":"ok","mode":"dev-stub"}`)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan error, 1)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	go func() {
		err := srv.Serve(ln)
		if err == http.ErrServerClosed {
			err = nil
		}
		done <- err
	}()
	return done, nil
}
