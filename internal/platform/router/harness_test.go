package router

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

type testMux struct{ h http.Handler }

func (m *testMux) Handle(_ string, h http.Handler) { m.h = h }

var testRoutes = []Route{
	{Method: "GET", Pattern: "/v1/things", OperationID: "listThings", Auth: "public"},
	{Method: "POST", Pattern: "/v1/things", OperationID: "createThing", Auth: "public", BodyLimit: 64},
	{Method: "GET", Pattern: "/v1/things/{id}", OperationID: "getThing", Auth: "public"},
	{Method: "GET", Pattern: "/v1/things/mine", OperationID: "getMine", Auth: "public"},
	{Method: "PATCH", Pattern: "/v1/things/{id}", OperationID: "patchThing", Auth: "public"},
	{Method: "GET", Pattern: "/v1/pinned", OperationID: "getPinned", Auth: "public", Pin: "files"},
	{Method: "GET", Pattern: "/v1/stream", OperationID: "getStream", Auth: "public", Pin: "stream"},
}

func ok(context.Context, *Request) (*Response, error) {
	return JSON(200, map[string]string{"ok": "1"}), nil
}

func handlers(over map[string]Handler) map[string]Handler {
	m := map[string]Handler{"listThings": ok, "createThing": ok, "getThing": ok, "getMine": ok, "patchThing": ok, "getPinned": ok}
	for k, v := range over {
		m[k] = v
	}
	return m
}

func build(t testing.TB, d Deps, hs map[string]Handler) http.Handler {
	t.Helper()
	if d.Logger == nil {
		d.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s, err := NewRegistry(testRoutes, d)
	if err != nil {
		t.Fatal(err)
	}
	for id, h := range hs {
		s.Handle(id, h)
	}
	m := &testMux{}
	s.Mount(m)
	return m.h
}

func do(h http.Handler, method, path string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := "testdata/" + name + ".golden.json"
	if *update {
		_ = os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(p, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(string(got)) {
		t.Fatalf("%s mismatch\nwant %s\ngot  %s", name, want, got)
	}
}

func newRequest(method, path string, body io.Reader) *http.Request {
	return httptest.NewRequest(method, path, body)
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
