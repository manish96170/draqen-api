package router

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func mustPanic(t *testing.T, want string, f func()) {
	t.Helper()
	defer func() {
		p, _ := recover().(string)
		if !strings.Contains(p, want) {
			t.Fatalf("panic %q, want it to contain %q", p, want)
		}
	}()
	f()
}

func TestBootFailures(t *testing.T) {
	s, _ := NewRegistry(testRoutes, Deps{})
	s.Handle("listThings", ok)
	mustPanic(t, "duplicate handler for listThings", func() { s.Handle("listThings", ok) })
	mustPanic(t, "unknown operation id nope", func() { s.Handle("nope", ok) })
	mustPanic(t, "nil handler", func() { s.Handle("getThing", nil) })
	mustPanic(t, "4 routes without a handler: GET /v1/things/mine (getMine), GET /v1/things/{id} (getThing), PATCH /v1/things/{id} (patchThing), POST /v1/things (createThing)",
		func() { s.Mount(&testMux{}) })
	for id, h := range handlers(nil) {
		if id != "listThings" && id != "getPinned" {
			s.Handle(id, h)
		}
	}
	s.Mount(&testMux{})
	mustPanic(t, "Handle after Mount", func() { s.Handle("getPinned", ok) })
}

func TestPinnedRoutesAreNotServedHere(t *testing.T) {
	w := do(build(t, Deps{}, handlers(nil)), "GET", "/v1/pinned", nil, "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("pinned route served by api: %d", w.Code)
	}
	s, _ := NewRegistry(testRoutes, Deps{Pin: "files"})
	s.Handle("getPinned", ok)
	m := &testMux{}
	s.Mount(m)
	if w := do(m.h, "GET", "/v1/pinned", nil, ""); w.Code != 200 {
		t.Fatalf("pin owner: %d", w.Code)
	}
	if w := do(m.h, "GET", "/v1/things", nil, ""); w.Code != 404 {
		t.Fatalf("api route on pinned function: %d", w.Code)
	}
}

func TestEveryResponseCarriesRequestID(t *testing.T) {
	h := build(t, Deps{}, handlers(map[string]Handler{
		"getThing": func(context.Context, *Request) (*Response, error) { panic("boom") },
	}))
	for _, c := range [][2]string{{"GET", "/v1/things"}, {"GET", "/nope"}, {"DELETE", "/v1/things"}, {"GET", "/v1/things/x"}, {"OPTIONS", "/v1/things"}} {
		w := do(h, c[0], c[1], nil, "")
		if id := w.Header().Get("X-Request-Id"); len(id) < 8 {
			t.Errorf("%v: X-Request-Id %q (status %d)", c, id, w.Code)
		}
	}
	w := do(h, "GET", "/v1/things/x", map[string]string{"X-Request-Id": "abc-1"}, "")
	if w.Code != 500 || w.Header().Get("X-Request-Id") != "abc-1" || strings.Contains(w.Body.String(), "boom") {
		t.Fatalf("panic response %d %q", w.Code, w.Body.String())
	}
}

func TestProblemGoldens(t *testing.T) {
	h := build(t, Deps{}, handlers(nil))
	hdr := map[string]string{"X-Request-Id": "req-1"}
	cases := []struct {
		name, method, path, body string
		status                   int
	}{
		{"route_not_found", "GET", "/v1/nope", "", 404},
		{"method_not_allowed", "DELETE", "/v1/things", "", 405},
		{"body_too_large", "POST", "/v1/things", strings.Repeat("x", 65), 413},
	}
	for _, c := range cases {
		w := do(h, c.method, c.path, hdr, c.body)
		if w.Code != c.status || w.Header().Get("Content-Type") != "application/problem+json" {
			t.Fatalf("%s: %d %s", c.name, w.Code, w.Header().Get("Content-Type"))
		}
		golden(t, c.name, w.Body.Bytes())
	}
	if got := do(h, "DELETE", "/v1/things", nil, "").Header().Get("Allow"); got != "GET, POST" {
		t.Fatalf("Allow = %q", got)
	}
}

func TestConcurrentServe(t *testing.T) {
	h := build(t, Deps{Metrics: &rec{}}, handlers(nil))
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if w := do(h, "GET", "/v1/things/x", nil, ""); w.Code != 200 {
					t.Error(w.Code)
				}
			}
		}()
	}
	wg.Wait()
}
