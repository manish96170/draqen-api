package bootest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Runtime is a fake Lambda Runtime API: it hands out the given events in order, records what the function posts and, once the events are
// used up, cancels the function's context so its loop ends.
type Runtime struct {
	srv    *httptest.Server
	mu     sync.Mutex
	events []string
	n      int
	posted []string
	cancel context.CancelFunc
}

func NewRuntime(t *testing.T, cancel context.CancelFunc, events ...string) *Runtime {
	t.Helper()
	r := &Runtime{events: events, cancel: cancel}
	r.srv = httptest.NewServer(r)
	t.Cleanup(r.srv.Close)
	return r
}

// Addr is the value of AWS_LAMBDA_RUNTIME_API.
func (r *Runtime) Addr() string { return strings.TrimPrefix(r.srv.URL, "http://") }

func (r *Runtime) Client() *http.Client { return r.srv.Client() }

// Posted lists "<response|error|init-error> <body>" in order.
func (r *Runtime) Posted() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.posted...)
}

func (r *Runtime) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := req.URL.Path
	if strings.HasSuffix(p, "/invocation/next") {
		if r.n >= len(r.events) {
			r.cancel()
			http.Error(w, "no more events", http.StatusGone)
			return
		}
		w.Header().Set("Lambda-Runtime-Aws-Request-Id", "req"+strconv.Itoa(r.n))
		w.Header().Set("Lambda-Runtime-Deadline-Ms", "4102444800000")
		w.Header().Set("Lambda-Runtime-Trace-Id", "Root=1-test-trace")
		_, _ = io.WriteString(w, r.events[r.n])
		r.n++
		return
	}
	b, _ := io.ReadAll(req.Body)
	kind := p[strings.LastIndex(p, "/")+1:]
	if strings.Contains(p, "/init/") {
		kind = "init-error"
	}
	r.posted = append(r.posted, kind+" "+string(b))
}
