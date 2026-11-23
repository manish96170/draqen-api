package router_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/router"
)

const tok = "key-a"

func TestIdemReplayHeaderAndOneExecution(t *testing.T) {
	f := newIdemFix(t, nil)
	a := f.do("POST", "/v1/things", tok, "k1", `{"a":1,"b":[1,2]}`)
	b := f.do("POST", "/v1/things", tok, "k1", "{ \"b\": [1, 2.0], \"a\": 1 }")
	if a.Code != 201 || b.Code != 201 || f.count("createThing") != 1 {
		t.Fatalf("codes %d %d runs %d", a.Code, b.Code, f.count("createThing"))
	}
	if a.Header().Get("Idempotent-Replay") != "" || b.Header().Get("Idempotent-Replay") != "true" || a.Body.String() != b.Body.String() {
		t.Fatalf("replay headers/body: %v %v", b.Header(), b.Body.String())
	}
	if ct := b.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}
}

func TestIdemKeyReuseDifferentBodyRouteAndParams(t *testing.T) {
	f := newIdemFix(t, nil)
	f.do("POST", "/v1/things", tok, "k", `{"a":1}`)
	if w := f.do("POST", "/v1/things", tok, "k", `{"a":2}`); w.Code != 409 || problemCode(w) != "idempotency_key_reuse" {
		t.Fatalf("body change: %d %s", w.Code, w.Body)
	}
	if w := f.do("POST", "/v1/things", tok, "k", `null`); problemCode(w) != "idempotency_key_reuse" {
		t.Fatal("absent and null must differ from an object")
	}
	f.do("PATCH", "/v1/things/1", tok, "p", `{"a":1}`)
	if w := f.do("PATCH", "/v1/things/2", tok, "p", `{"a":1}`); problemCode(w) != "idempotency_key_reuse" {
		t.Fatal("a path parameter change is a different request")
	}
	if f.do("PATCH", "/v1/things/1", tok, "p", `{"a":1}`).Header().Get("Idempotent-Replay") != "true" {
		t.Fatal("same parameters replay")
	}
}

func TestIdemInProgressThenReleaseOn5xx(t *testing.T) {
	enter, leave := make(chan struct{}), make(chan struct{})
	var first sync.Once
	f := newIdemFix(t, map[string]router.Handler{"createThing": func(ctx context.Context, r *router.Request) (*router.Response, error) {
		fail := false
		first.Do(func() { fail = true; close(enter); <-leave })
		if fail {
			return nil, context.DeadlineExceeded
		}
		return router.Created(map[string]string{"ok": "2"}), nil
	}})
	done := make(chan *httpResult)
	go func() { done <- &httpResult{f.do("POST", "/v1/things", tok, "k", `{}`).Code} }()
	<-enter
	w := f.do("POST", "/v1/things", tok, "k", `{}`)
	if w.Code != 409 || problemCode(w) != "request_in_progress" || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("in progress: %d %v %s", w.Code, w.Header(), w.Body)
	}
	close(leave)
	if r := <-done; r.code < 500 {
		t.Fatalf("first answered %d, want 5xx", r.code)
	}
	if w := f.do("POST", "/v1/things", tok, "k", `{}`); w.Code != 201 || f.count("createThing") != 2 {
		t.Fatalf("after 5xx the key must be free: %d runs %d", w.Code, f.count("createThing"))
	}
}

type httpResult struct{ code int }

func TestIdemPanicReleasesClaim(t *testing.T) {
	var n int
	f := newIdemFix(t, map[string]router.Handler{"createThing": func(context.Context, *router.Request) (*router.Response, error) {
		if n++; n == 1 {
			panic("boom")
		}
		return router.Created(nil), nil
	}})
	if w := f.do("POST", "/v1/things", tok, "k", `{}`); w.Code != 500 {
		t.Fatalf("panic: %d", w.Code)
	}
	if w := f.do("POST", "/v1/things", tok, "k", `{}`); w.Code != 201 {
		t.Fatalf("claim must be released by a panic: %d %s", w.Code, w.Body)
	}
}

func TestIdemOversizeReplayUnavailable(t *testing.T) {
	big := strings.Repeat("x", 70<<10)
	f := newIdemFix(t, map[string]router.Handler{"createThing": func(context.Context, *router.Request) (*router.Response, error) {
		return router.Created(map[string]string{"v": big}), nil
	}})
	if a := f.do("POST", "/v1/things", tok, "k", `{}`); a.Code != 201 || !strings.Contains(a.Body.String(), big[:100]) {
		t.Fatal("the first response is complete")
	}
	if w := f.do("POST", "/v1/things", tok, "k", `{}`); w.Code != 409 || problemCode(w) != "replay_unavailable" || f.count("createThing") != 1 {
		t.Fatalf("oversize replay: %d %s", w.Code, w.Body)
	}
}

func TestIdemIsolationCredentialWorkspaceAndRoute(t *testing.T) {
	f := newIdemFix(t, nil)
	f.do("POST", "/v1/things", tok, "k", `{}`)
	f.do("POST", "/v1/things", "key-a2", "k", `{}`)
	f.do("POST", "/v1/things", "session-a", "k", `{}`)
	f.do("POST", "/v1/things", "session-a", "k", `{}`, "X-Draqen-Workspace", "delta")
	if f.count("createThing") != 4 {
		t.Fatalf("one key from 3 credentials and 2 workspaces must run 4 times, ran %d", f.count("createThing"))
	}
	if f.do("POST", "/v1/things", "key-a2", "k", `{}`).Header().Get("Idempotent-Replay") != "true" || f.count("createThing") != 4 {
		t.Fatal("a credential replays its own answer")
	}
	if w := f.do("POST", "/v1/plain", tok, "k", `{}`); w.Header().Get("Idempotent-Replay") != "" || w.Code != 201 {
		t.Fatal("same key on another route is independent")
	}
}

func TestIdemParallelIdenticalPostsRunOnce(t *testing.T) {
	f := newIdemFix(t, nil)
	var wg sync.WaitGroup
	codes := make(chan string, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := f.do("POST", "/v1/things", tok, "same", `{"x":1}`)
			codes <- http.StatusText(w.Code) + problemCode(w)
		}()
	}
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != "Created" && c != "Conflictrequest_in_progress" {
			t.Fatalf("unexpected outcome %q", c)
		}
	}
	if f.count("createThing") != 1 {
		t.Fatalf("handler ran %d times", f.count("createThing"))
	}
}

func TestIdemIgnoredWhenNotApplicable(t *testing.T) {
	f := newIdemFix(t, nil)
	f.do("GET", "/v1/things", tok, "k", "")
	f.do("GET", "/v1/things", tok, "k", "")
	f.do("POST", "/v1/plain", tok, "k", `{}`)
	f.do("POST", "/v1/plain", tok, "k", `{}`)
	if f.count("listThings") != 2 || f.count("plain") != 2 {
		t.Fatal("GET and routes without x-idempotent ignore the key")
	}
	if w := f.do("POST", "/v1/things", tok, "", `{}`); w.Code != 201 {
		t.Fatal("no key: runs unclaimed")
	}
}
