package boot

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A server that holds /next for longer than PostTimeout is fine (the long-poll has no timeout); one that never answers a post is cut off.
func TestPostsAreBoundedButTheLongPollIsNot(t *testing.T) {
	var polls atomic.Int32
	release := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/invocation/next") {
			time.Sleep(150 * time.Millisecond) // longer than PostTimeout below
			polls.Add(1)
			w.Header().Set("Lambda-Runtime-Aws-Request-Id", "r1")
			_, _ = io.WriteString(w, `{"n":1}`)
			return
		}
		select { // a stalled post
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer cancel()
	defer close(release) // runs first: the stalled handler returns, so Close does not wait for it
	rt := Runtime{API: strings.TrimPrefix(srv.URL, "http://"), Client: srv.Client(), PostTimeout: 50 * time.Millisecond}
	start := time.Now()
	err := RunLambda(ctx, rt, Typed(func(context.Context, event) (event, error) { return event{}, nil }))
	if err == nil || polls.Load() != 1 {
		t.Fatalf("err=%v polls=%d: the slow long-poll must succeed and the stalled post must fail", err, polls.Load())
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}
