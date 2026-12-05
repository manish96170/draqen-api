package adapters

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// A request that never ends spends the whole drain budget; the flush must still get a live context of its own.
func TestFlushGetsAFreshContextAfterTheDrainExpired(t *testing.T) {
	ln := newMemListener()
	inflight, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(inflight)
		<-release
	})}
	ctx, stop := context.WithCancel(context.Background())
	type seen struct {
		err      error
		deadline bool
	}
	flushed := make(chan seen, 1)
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, srv, ln, HTTPOptions{Shutdown: 20 * time.Millisecond, Flush: func(fctx context.Context) {
			_, dl := fctx.Deadline()
			flushed <- seen{fctx.Err(), dl}
		}})
	}()
	go func() {
		c := &http.Client{Transport: &http.Transport{DialContext: ln.dial}}
		if resp, err := c.Get("http://mem/"); err == nil {
			_ = resp.Body.Close()
		}
	}()
	<-inflight
	stop()
	if err := <-done; err == nil {
		t.Fatal("the drain must have expired with an error")
	}
	if s := <-flushed; s.err != nil || !s.deadline {
		t.Fatalf("flush context: err=%v bounded=%v", s.err, s.deadline)
	}
}
